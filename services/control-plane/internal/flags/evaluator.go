package flags

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// EvalSubject holds the request context for deterministic Edge flag evaluation.
type EvalSubject struct {
	SubjectID string `json:"subject_id"`
	Country   string `json:"country"`
	Device    string `json:"device"`
	Email     string `json:"email"`
}

// HashSubject returns a privacy-preserving hex hash for event attribution.
func HashSubject(projectID, subjectID, salt string) string {
	s := strings.TrimSpace(subjectID)
	if s == "" {
		s = "anon"
	}
	sum := sha256.Sum256([]byte(projectID + "|" + s + "|" + salt))
	return hex.EncodeToString(sum[:12])
}

// DeterministicBucket computes a sticky 0..99 bucket using SHA-256(projectID:flagKey:subjectID).
func DeterministicBucket(projectID, flagKey, subjectID string) int {
	s := strings.TrimSpace(subjectID)
	if s == "" {
		s = "anonymous"
	}
	sum := sha256.Sum256([]byte(projectID + ":" + flagKey + ":" + s))
	n := binary.BigEndian.Uint32(sum[:4])
	return int(n % 100)
}

func payloadForVariant(flag domain.FeatureFlag, variant string) any {
	for _, v := range flag.Variants {
		if v.Name == variant {
			return v.Payload
		}
	}
	return nil
}

func variantIsEnabled(flag domain.FeatureFlag, variant string) bool {
	v := strings.ToLower(strings.TrimSpace(variant))
	if v == "" || v == "off" || v == "false" || v == "disabled" {
		return false
	}
	if flag.FlagType == "boolean" && v == strings.ToLower(strings.TrimSpace(flag.DefaultVariant)) && v != "on" && v != "true" {
		return false
	}
	return true
}

func subjectAttr(sub EvalSubject, attr string) string {
	switch strings.ToLower(strings.TrimSpace(attr)) {
	case "country":
		return strings.ToUpper(strings.TrimSpace(sub.Country))
	case "user_id":
		return strings.TrimSpace(sub.SubjectID)
	case "device":
		return strings.ToLower(strings.TrimSpace(sub.Device))
	case "email_domain":
		email := strings.ToLower(strings.TrimSpace(sub.Email))
		if at := strings.LastIndex(email, "@"); at >= 0 && at+1 < len(email) {
			return email[at+1:]
		}
		return ""
	default:
		return ""
	}
}

func ruleMatches(rule domain.FeatureFlagTargetingRule, sub EvalSubject) bool {
	val := subjectAttr(sub, rule.Attribute)
	if val == "" || len(rule.Values) == 0 {
		return false
	}
	op := strings.ToLower(strings.TrimSpace(rule.Operator))
	valLower := strings.ToLower(val)
	for _, candidate := range rule.Values {
		c := strings.TrimSpace(candidate)
		if c == "" {
			continue
		}
		cLower := strings.ToLower(c)
		switch op {
		case "equals":
			if valLower == cLower {
				return true
			}
		case "contains":
			if strings.Contains(valLower, cLower) {
				return true
			}
		case "in", "":
			if valLower == cLower {
				return true
			}
		}
	}
	return false
}

// EvaluateFlag deterministically evaluates one feature flag for a subject.
func EvaluateFlag(flag domain.FeatureFlag, sub EvalSubject) domain.FeatureFlagEvaluation {
	defVar := strings.TrimSpace(flag.DefaultVariant)
	if defVar == "" {
		if flag.FlagType == "boolean" {
			defVar = "off"
		} else if len(flag.Variants) > 0 {
			defVar = flag.Variants[0].Name
		} else {
			defVar = "control"
		}
	}
	bucket := DeterministicBucket(flag.ProjectID, flag.Key, sub.SubjectID)

	// 1. Instant Kill Switch always wins immediately.
	if flag.KillSwitched {
		return domain.FeatureFlagEvaluation{
			Key:      flag.Key,
			Variant:  defVar,
			Enabled:  false,
			Payload:  payloadForVariant(flag, defVar),
			Reason:   "kill_switch",
			Bucket:   bucket,
			Version:  flag.Version,
			FlagType: flag.FlagType,
		}
	}

	// 2. Disabled flag returns default variant.
	if !flag.Enabled {
		return domain.FeatureFlagEvaluation{
			Key:      flag.Key,
			Variant:  defVar,
			Enabled:  false,
			Payload:  payloadForVariant(flag, defVar),
			Reason:   "disabled",
			Bucket:   bucket,
			Version:  flag.Version,
			FlagType: flag.FlagType,
		}
	}

	// 3. Evaluate targeting rules in order.
	for _, rule := range flag.TargetingRules {
		if ruleMatches(rule, sub) && strings.TrimSpace(rule.Variant) != "" {
			chosen := strings.TrimSpace(rule.Variant)
			return domain.FeatureFlagEvaluation{
				Key:      flag.Key,
				Variant:  chosen,
				Enabled:  variantIsEnabled(flag, chosen),
				Payload:  payloadForVariant(flag, chosen),
				Reason:   "targeting_rule",
				Bucket:   bucket,
				Version:  flag.Version,
				FlagType: flag.FlagType,
			}
		}
	}

	// 4. Rollout percentage gate.
	rollout := flag.RolloutPercent
	if rollout < 0 {
		rollout = 0
	}
	if rollout > 100 {
		rollout = 100
	}
	if bucket >= rollout {
		return domain.FeatureFlagEvaluation{
			Key:      flag.Key,
			Variant:  defVar,
			Enabled:  false,
			Payload:  payloadForVariant(flag, defVar),
			Reason:   "rollout_excluded",
			Bucket:   bucket,
			Version:  flag.Version,
			FlagType: flag.FlagType,
		}
	}

	// 5. Boolean flag inside rollout -> "on" (or first non-default variant).
	if flag.FlagType == "boolean" || len(flag.Variants) == 0 {
		chosen := "on"
		for _, v := range flag.Variants {
			if strings.TrimSpace(v.Name) != "" && v.Name != defVar {
				chosen = v.Name
				break
			}
		}
		return domain.FeatureFlagEvaluation{
			Key:      flag.Key,
			Variant:  chosen,
			Enabled:  true,
			Payload:  payloadForVariant(flag, chosen),
			Reason:   "rollout_bucket",
			Bucket:   bucket,
			Version:  flag.Version,
			FlagType: flag.FlagType,
		}
	}

	// 6. Weighted multivariate / experiment allocation using sticky secondary bucket.
	totalWeight := 0
	for _, v := range flag.Variants {
		if v.Weight > 0 {
			totalWeight += v.Weight
		}
	}
	if totalWeight <= 0 {
		chosen := flag.Variants[0].Name
		return domain.FeatureFlagEvaluation{
			Key:      flag.Key,
			Variant:  chosen,
			Enabled:  variantIsEnabled(flag, chosen),
			Payload:  flag.Variants[0].Payload,
			Reason:   "rollout_bucket",
			Bucket:   bucket,
			Version:  flag.Version,
			FlagType: flag.FlagType,
		}
	}

	// Secondary deterministic hash so variant weights stay balanced even when rollout < 100%.
	varBucket := DeterministicBucket(flag.ProjectID, flag.Key+"#variant", sub.SubjectID)
	scaled := (varBucket * totalWeight) / 100
	acc := 0
	chosen := flag.Variants[len(flag.Variants)-1]
	for _, v := range flag.Variants {
		w := v.Weight
		if w < 0 {
			w = 0
		}
		acc += w
		if scaled < acc {
			chosen = v
			break
		}
	}
	return domain.FeatureFlagEvaluation{
		Key:      flag.Key,
		Variant:  chosen.Name,
		Enabled:  variantIsEnabled(flag, chosen.Name),
		Payload:  chosen.Payload,
		Reason:   "rollout_bucket",
		Bucket:   bucket,
		Version:  flag.Version,
		FlagType: flag.FlagType,
	}
}

// ComputeResults aggregates per-variant exposures, conversions, relative lift vs control,
// statistical confidence, and Upgrade 20 Core Web Vitals average LCP ms.
func ComputeResults(flag domain.FeatureFlag, events []domain.FeatureFlagEvent, rangeStr string) domain.FeatureFlagResults {
	type agg struct {
		exposures   int
		conversions int
		lcpSum      float64
		lcpCount    int
		totalValue  float64
	}
	order := make([]string, 0, len(flag.Variants)+2)
	seen := map[string]bool{}
	addOrder := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		order = append(order, name)
	}
	for _, v := range flag.Variants {
		addOrder(v.Name)
	}
	if len(order) == 0 {
		addOrder(flag.DefaultVariant)
		addOrder("on")
	}

	stats := make(map[string]*agg)
	for _, name := range order {
		stats[name] = &agg{}
	}
	totalExp := 0
	totalConv := 0
	for _, ev := range events {
		v := strings.TrimSpace(ev.Variant)
		if v == "" {
			v = flag.DefaultVariant
		}
		addOrder(v)
		st, ok := stats[v]
		if !ok {
			st = &agg{}
			stats[v] = st
		}
		switch ev.EventType {
		case "exposure":
			st.exposures++
			totalExp++
		case "conversion":
			st.conversions++
			totalConv++
		}
		if ev.LCPMs != nil && *ev.LCPMs > 0 {
			st.lcpSum += *ev.LCPMs
			st.lcpCount++
		}
		if ev.ConversionValue != nil {
			st.totalValue += *ev.ConversionValue
		}
	}

	control := order[0]
	for _, name := range order {
		low := strings.ToLower(name)
		if low == "control" || low == "off" || low == strings.ToLower(flag.DefaultVariant) {
			control = name
			break
		}
	}
	ctrlAgg := stats[control]
	ctrlRate := 0.0
	if ctrlAgg != nil && ctrlAgg.exposures > 0 {
		ctrlRate = float64(ctrlAgg.conversions) / float64(ctrlAgg.exposures)
	}

	variants := make([]domain.FeatureFlagVariantResult, 0, len(order))
	for _, name := range order {
		st := stats[name]
		rate := 0.0
		if st.exposures > 0 {
			rate = float64(st.conversions) / float64(st.exposures)
		}
		lift := 0.0
		confidence := "insufficient_data"
		if name == control {
			confidence = "baseline"
		} else if ctrlRate > 0 && st.exposures > 0 {
			lift = ((rate - ctrlRate) / ctrlRate) * 100
			confidence = computeConfidence(ctrlAgg.exposures, ctrlAgg.conversions, st.exposures, st.conversions)
		} else if st.exposures > 0 && st.conversions > 0 && ctrlAgg != nil && ctrlAgg.exposures > 0 {
			lift = 100
			confidence = computeConfidence(ctrlAgg.exposures, ctrlAgg.conversions, st.exposures, st.conversions)
		}
		avgLCP := 0.0
		if st.lcpCount > 0 {
			avgLCP = math.Round((st.lcpSum/float64(st.lcpCount))*10) / 10
		}
		variants = append(variants, domain.FeatureFlagVariantResult{
			Variant:        name,
			Exposures:      st.exposures,
			Conversions:    st.conversions,
			ConversionRate: math.Round(rate*10000) / 100, // percentage 0..100
			LiftPct:        math.Round(lift*10) / 10,
			Confidence:     confidence,
			AvgLCPMs:       avgLCP,
			LCPSamples:     st.lcpCount,
			TotalValue:     math.Round(st.totalValue*100) / 100,
		})
	}

	// Keep control first, then alphabetical for stability
	sort.SliceStable(variants, func(i, j int) bool {
		if variants[i].Variant == control {
			return true
		}
		if variants[j].Variant == control {
			return false
		}
		return false
	})

	return domain.FeatureFlagResults{
		FlagID:           flag.ID,
		FlagKey:          flag.Key,
		FlagName:         flag.Name,
		FlagType:         flag.FlagType,
		Range:            rangeStr,
		ControlVariant:   control,
		TotalExposures:   totalExp,
		TotalConversions: totalConv,
		Variants:         variants,
	}
}

func computeConfidence(n1, c1, n2, c2 int) string {
	if n1 < 10 || n2 < 10 {
		return "insufficient_data"
	}
	p1 := float64(c1) / float64(n1)
	p2 := float64(c2) / float64(n2)
	pPool := float64(c1+c2) / float64(n1+n2)
	se := math.Sqrt(pPool * (1 - pPool) * (1.0/float64(n1) + 1.0/float64(n2)))
	if se == 0 {
		return "low"
	}
	z := math.Abs(p2-p1) / se
	switch {
	case z >= 1.96:
		return "high"
	case z >= 1.28:
		return "medium"
	default:
		return "low"
	}
}

// ParseRange maps "24h" | "7d" | "30d" into a normalized label and start timestamp.
func ParseRange(raw string) (string, time.Time) {
	now := time.Now().UTC()
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "24h":
		return "24h", now.Add(-24 * time.Hour)
	case "30d":
		return "30d", now.Add(-30 * 24 * time.Hour)
	default:
		return "7d", now.Add(-7 * 24 * time.Hour)
	}
}
