package storage

import "strings"

// RealR2Credentials reports whether account and S3 credentials are real,
// non-placeholder values. Live mode must never be advertised otherwise.
func RealR2Credentials(accountID, accessKey, secretKey string) bool {
	accountID = strings.TrimSpace(accountID)
	accessKey = strings.TrimSpace(accessKey)
	secretKey = strings.TrimSpace(secretKey)
	if accountID == "" || strings.EqualFold(accountID, "demo-cf-account-001") {
		return false
	}
	if accessKey == "" || strings.EqualFold(accessKey, "r2_dev_key") {
		return false
	}
	if secretKey == "" || strings.EqualFold(secretKey, "r2_dev_key") || strings.EqualFold(secretKey, "r2_dev_secret") {
		return false
	}
	return true
}

// EffectiveR2Mode returns "live" only when live mode was requested AND real credentials exist.
func EffectiveR2Mode(mode, accountID, accessKey, secretKey string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "live") && RealR2Credentials(accountID, accessKey, secretKey) {
		return "live"
	}
	return "stub"
}

// NewConfiguredR2Client selects stub or live from configuration, falling back to
// the safe stub when live mode is requested without real R2 credentials.
// NewR2Client itself is unchanged so existing unit tests that construct an
// uncredentialed live client still observe Mode() == "live" and credential errors.
func NewConfiguredR2Client(mode, endpoint, accountID, apiToken, accessKey, secretKey string) R2Client {
	return NewR2Client(EffectiveR2Mode(mode, accountID, accessKey, secretKey), endpoint, accountID, apiToken, accessKey, secretKey)
}
