package aigateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/envvars"
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type CompletionResult struct {
	Provider         string
	Model            string
	Content          string
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	CostUSD          float64
	FallbackUsed     bool
}

var validProviders = map[string]string{
	"xai":       "grok-3-mini",
	"openai":    "gpt-4o-mini",
	"anthropic": "claude-3-5-haiku-latest",
	"gemini":    "gemini-2.5-flash",
}

func IsValidProvider(p string) bool {
	_, ok := validProviders[strings.ToLower(strings.TrimSpace(p))]
	return ok
}

func DefaultModelForProvider(p string) string {
	if m, ok := validProviders[strings.ToLower(strings.TrimSpace(p))]; ok {
		return m
	}
	return "grok-3-mini"
}

// EstimateCostUSD calculates approximate USD cost per 1K tokens by provider.
func EstimateCostUSD(provider string, promptTokens, completionTokens int) float64 {
	var inRate, outRate float64
	switch strings.ToLower(provider) {
	case "xai":
		inRate, outRate = 0.0003, 0.0005
	case "openai":
		inRate, outRate = 0.00015, 0.0006
	case "anthropic":
		inRate, outRate = 0.0008, 0.004
	case "gemini":
		inRate, outRate = 0.00015, 0.0006
	default:
		inRate, outRate = 0.0003, 0.0006
	}
	cost := (float64(promptTokens)/1000.0)*inRate + (float64(completionTokens)/1000.0)*outRate
	if cost < 0.00001 {
		cost = 0.00001
	}
	return cost
}

func estimateTokens(text string) int {
	n := len(strings.Fields(text))
	if n == 0 {
		return 1
	}
	return int(float64(n)*1.35) + 4
}

// EncryptProviderKeys encrypts raw provider keys into JSON using KeyRing (if available).
func EncryptProviderKeys(ring *envvars.KeyRing, existingJSON string, updates map[string]string) (string, error) {
	cur := DecryptProviderKeys(ring, existingJSON)
	for k, v := range updates {
		prov := strings.ToLower(strings.TrimSpace(k))
		if !IsValidProvider(prov) {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" {
			delete(cur, prov)
		} else if !strings.Contains(v, "••••") {
			cur[prov] = v
		}
	}
	stored := make(map[string]string, len(cur))
	for k, v := range cur {
		if ring != nil {
			enc, err := ring.Encrypt(v)
			if err != nil {
				return "", err
			}
			stored[k] = "enc:" + enc
		} else {
			stored[k] = v
		}
	}
	b, err := json.Marshal(stored)
	return string(b), err
}

// DecryptProviderKeys decrypts stored provider keys.
func DecryptProviderKeys(ring *envvars.KeyRing, storedJSON string) map[string]string {
	out := make(map[string]string)
	if strings.TrimSpace(storedJSON) == "" {
		return out
	}
	var stored map[string]string
	if err := json.Unmarshal([]byte(storedJSON), &stored); err != nil {
		return out
	}
	for k, v := range stored {
		if strings.HasPrefix(v, "enc:") && ring != nil {
			if dec, err := ring.Decrypt(strings.TrimPrefix(v, "enc:")); err == nil {
				out[k] = dec
				continue
			}
		}
		out[k] = v
	}
	return out
}

// MaskProviderKeys returns safe display masks (e.g. sk-••••9f2a) for GET /config.
func MaskProviderKeys(ring *envvars.KeyRing, storedJSON string) map[string]string {
	raw := DecryptProviderKeys(ring, storedJSON)
	masked := make(map[string]string, len(raw))
	for k, v := range raw {
		if len(v) <= 8 {
			masked[k] = "••••"
		} else {
			masked[k] = v[:3] + "••••" + v[len(v)-4:]
		}
	}
	return masked
}

// ExecuteWithFallback attempts primary provider then configured fallbacks.
// When no upstream key is configured for a provider, runs deterministic sandbox mode
// so developers can test caching, fallback, spend caps, and telemetry out of the box.
func ExecuteWithFallback(
	ctx context.Context,
	httpClient *http.Client,
	primaryProvider, requestedModel string,
	fallbacks []string,
	keys map[string]string,
	messages []ChatMessage,
	temperature float64,
	simulateFailProvider string,
) (CompletionResult, error) {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 25 * time.Second}
	}
	chain := []string{strings.ToLower(strings.TrimSpace(primaryProvider))}
	seen := map[string]bool{chain[0]: true}
	for _, fb := range fallbacks {
		fb = strings.ToLower(strings.TrimSpace(fb))
		if IsValidProvider(fb) && !seen[fb] {
			chain = append(chain, fb)
			seen[fb] = true
		}
	}

	var lastErr error
	for idx, prov := range chain {
		model := requestedModel
		if idx > 0 || strings.TrimSpace(model) == "" {
			model = DefaultModelForProvider(prov)
		}
		if simulateFailProvider != "" && strings.EqualFold(simulateFailProvider, prov) {
			lastErr = fmt.Errorf("simulated upstream 503 for provider %s", prov)
			continue
		}
		apiKey := strings.TrimSpace(keys[prov])
		if apiKey != "" {
			res, err := callLiveProvider(ctx, httpClient, prov, model, apiKey, messages, temperature)
			if err == nil {
				res.FallbackUsed = idx > 0
				return res, nil
			}
			lastErr = err
			continue
		}
		res := simulateCompletion(prov, model, messages, idx > 0)
		return res, nil
	}
	if lastErr == nil {
		lastErr = errors.New("all AI providers failed")
	}
	return CompletionResult{}, lastErr
}

func simulateCompletion(provider, model string, messages []ChatMessage, fallbackUsed bool) CompletionResult {
	var promptBuilder strings.Builder
	lastUser := ""
	for _, m := range messages {
		promptBuilder.WriteString(m.Content)
		promptBuilder.WriteByte(' ')
		if strings.EqualFold(m.Role, "user") {
			lastUser = strings.TrimSpace(m.Content)
		}
	}
	if lastUser == "" && len(messages) > 0 {
		lastUser = strings.TrimSpace(messages[len(messages)-1].Content)
	}
	if len(lastUser) > 140 {
		lastUser = lastUser[:140] + "..."
	}
	fbNote := ""
	if fallbackUsed {
		fbNote = " (served via automatic provider fallback)"
	}
	reply := fmt.Sprintf("[PopDeploy AI Gateway · %s/%s%s] Processed your prompt: %q. Configure a live %s API key in AI Gateway Settings to proxy directly to upstream models; repeated identical prompts are served from Semantic Cache at $0.00 marginal cost.",
		provider, model, fbNote, lastUser, strings.ToUpper(provider))
	pTok := estimateTokens(promptBuilder.String())
	cTok := estimateTokens(reply)
	return CompletionResult{
		Provider:         provider,
		Model:            model,
		Content:          reply,
		PromptTokens:     pTok,
		CompletionTokens: cTok,
		TotalTokens:      pTok + cTok,
		CostUSD:          EstimateCostUSD(provider, pTok, cTok),
		FallbackUsed:     fallbackUsed,
	}
}

func callLiveProvider(ctx context.Context, client *http.Client, provider, model, apiKey string, messages []ChatMessage, temperature float64) (CompletionResult, error) {
	switch provider {
	case "xai", "openai":
		endpoint := "https://api.openai.com/v1/chat/completions"
		if provider == "xai" {
			endpoint = "https://api.x.ai/v1/chat/completions"
		}
		body, _ := json.Marshal(map[string]any{
			"model":       model,
			"messages":    messages,
			"temperature": temperature,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return CompletionResult{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+apiKey)
		resp, err := client.Do(req)
		if err != nil {
			return CompletionResult{}, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		if resp.StatusCode >= 400 {
			return CompletionResult{}, fmt.Errorf("%s upstream %d: %s", provider, resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var parsed struct {
			Choices []struct {
				Message ChatMessage `json:"message"`
			} `json:"choices"`
			Usage struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
				TotalTokens      int `json:"total_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
			return CompletionResult{}, fmt.Errorf("%s invalid response", provider)
		}
		pTok, cTok := parsed.Usage.PromptTokens, parsed.Usage.CompletionTokens
		if pTok == 0 {
			pTok = estimateTokens(messages[len(messages)-1].Content)
		}
		if cTok == 0 {
			cTok = estimateTokens(parsed.Choices[0].Message.Content)
		}
		return CompletionResult{
			Provider:         provider,
			Model:            model,
			Content:          parsed.Choices[0].Message.Content,
			PromptTokens:     pTok,
			CompletionTokens: cTok,
			TotalTokens:      pTok + cTok,
			CostUSD:          EstimateCostUSD(provider, pTok, cTok),
		}, nil
	case "anthropic":
		body, _ := json.Marshal(map[string]any{
			"model":      model,
			"max_tokens": 1024,
			"messages":   messages,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.anthropic.com/v1/messages", bytes.NewReader(body))
		if err != nil {
			return CompletionResult{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		resp, err := client.Do(req)
		if err != nil {
			return CompletionResult{}, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		if resp.StatusCode >= 400 {
			return CompletionResult{}, fmt.Errorf("anthropic upstream %d", resp.StatusCode)
		}
		var parsed struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			Usage struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Content) == 0 {
			return CompletionResult{}, errors.New("anthropic invalid response")
		}
		pTok, cTok := parsed.Usage.InputTokens, parsed.Usage.OutputTokens
		return CompletionResult{
			Provider:         provider,
			Model:            model,
			Content:          parsed.Content[0].Text,
			PromptTokens:     pTok,
			CompletionTokens: cTok,
			TotalTokens:      pTok + cTok,
			CostUSD:          EstimateCostUSD(provider, pTok, cTok),
		}, nil
	case "gemini":
		endpoint := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", model, apiKey)
		prompt := ""
		for _, m := range messages {
			prompt += m.Role + ": " + m.Content + "\n"
		}
		body, _ := json.Marshal(map[string]any{
			"contents": []map[string]any{{"parts": []map[string]string{{"text": prompt}}}},
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return CompletionResult{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return CompletionResult{}, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		if resp.StatusCode >= 400 {
			return CompletionResult{}, fmt.Errorf("gemini upstream %d", resp.StatusCode)
		}
		var parsed struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
			return CompletionResult{}, errors.New("gemini invalid response")
		}
		txt := parsed.Candidates[0].Content.Parts[0].Text
		pTok, cTok := estimateTokens(prompt), estimateTokens(txt)
		return CompletionResult{
			Provider:         provider,
			Model:            model,
			Content:          txt,
			PromptTokens:     pTok,
			CompletionTokens: cTok,
			TotalTokens:      pTok + cTok,
			CostUSD:          EstimateCostUSD(provider, pTok, cTok),
		}, nil
	default:
		return CompletionResult{}, fmt.Errorf("unsupported provider %q", provider)
	}
}
