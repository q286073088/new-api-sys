package setting

// OfficialPaymentConfig contains one direct merchant's configuration. Secrets
// are write-only at the API boundary; persisted versions are never API DTOs.
type OfficialPaymentConfig struct {
	Version              int    `json:"version"`
	Provider             string `json:"provider"`
	Enabled              bool   `json:"enabled"`
	Desktop              bool   `json:"desktop"`
	Mobile               bool   `json:"mobile"`
	AppID                string `json:"app_id"`
	MerchantID           string `json:"merchant_id"`
	PrivateKey           string `json:"private_key"`
	PrivateKeyConfigured bool   `json:"private_key_configured"`
	VerificationMode     string `json:"verification_mode"`
	PublicKey            string `json:"public_key"`
	PublicKeyID          string `json:"public_key_id"`
	AppCertificate       string `json:"app_certificate"`
	RootCertificate      string `json:"root_certificate"`
	PlatformCertificate  string `json:"platform_certificate"`
	CertificateSerial    string `json:"certificate_serial"`
	APIv3Key             string `json:"api_v3_key"`
	APIv3KeyConfigured   bool   `json:"api_v3_key_configured"`
	Sandbox              bool   `json:"sandbox"`
	WebsiteURL           string `json:"website_url"`
	WebsiteName          string `json:"website_name"`
}

func (c OfficialPaymentConfig) Masked() OfficialPaymentConfig {
	c.PrivateKeyConfigured = c.PrivateKey != ""
	c.APIv3KeyConfigured = c.APIv3Key != ""
	c.PrivateKey, c.APIv3Key = "", ""
	return c
}
