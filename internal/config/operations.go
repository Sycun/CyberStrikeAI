package config

// OperationsConfig controls shared research, observability and execution services.
// Secrets and storage roots are deliberately not configurable by tool arguments.
type OperationsConfig struct {
	FetchEnabled          bool             `yaml:"fetch_enabled" json:"fetch_enabled"`
	HTTPEnabled           bool             `yaml:"http_enabled" json:"http_enabled"`
	RecordHTTP            bool             `yaml:"record_http" json:"record_http"`
	RecordLLM             bool             `yaml:"record_llm" json:"record_llm"`
	RetentionDays         int              `yaml:"retention_days" json:"retention_days"`
	MaxBodyBytes          int              `yaml:"max_body_bytes" json:"max_body_bytes"`
	AllowPrivateHTTP      bool             `yaml:"allow_private_http" json:"allow_private_http"`
	ScriptReview          bool             `yaml:"script_review" json:"script_review"`
	AssetEnrichEnabled    bool             `yaml:"asset_enrich_enabled" json:"asset_enrich_enabled"`
	AssetEnrichHTTPProbe  bool             `yaml:"asset_enrich_http_probe" json:"asset_enrich_http_probe"`
	CleanRoomRetest       bool             `yaml:"clean_room_retest" json:"clean_room_retest"`
	TrafficIntelEnabled   *bool            `yaml:"traffic_intel_enabled,omitempty" json:"traffic_intel_enabled,omitempty"`
	LoginGuardMaxFailures int              `yaml:"login_guard_max_failures,omitempty" json:"login_guard_max_failures,omitempty"`
	OTelEndpoint          string           `yaml:"otel_endpoint,omitempty" json:"otel_endpoint,omitempty"`
	OTelServiceName       string           `yaml:"otel_service_name,omitempty" json:"otel_service_name,omitempty"`
	OOB                   OOBConfig        `yaml:"oob" json:"oob"`
	PurpleTeam            PurpleTeamConfig `yaml:"purple_team" json:"purple_team"`
	Sandbox               SandboxConfig    `yaml:"sandbox" json:"sandbox"`
}

func (c OperationsConfig) TrafficIntelEffective() bool {
	return c.TrafficIntelEnabled == nil || *c.TrafficIntelEnabled
}

func (c OperationsConfig) LoginGuardMaxFailuresEffective() int {
	if c.LoginGuardMaxFailures <= 0 {
		return 5
	}
	return c.LoginGuardMaxFailures
}

// OOBConfig configures dual-mode Out-of-Band verification: built-in Go HTTP/DNS
// listeners alongside an optional self-hosted Interactsh server for NAT/local hosts.
type OOBConfig struct {
	Enabled             bool   `yaml:"enabled" json:"enabled"`
	HTTPListenAddr      string `yaml:"http_listen_addr,omitempty" json:"http_listen_addr,omitempty"`
	DNSListenAddr       string `yaml:"dns_listen_addr,omitempty" json:"dns_listen_addr,omitempty"`
	PublicDomain        string `yaml:"public_domain,omitempty" json:"public_domain,omitempty"`
	PublicHTTPBaseURL   string `yaml:"public_http_base_url,omitempty" json:"public_http_base_url,omitempty"`
	InteractshServerURL string `yaml:"interactsh_server_url,omitempty" json:"interactsh_server_url,omitempty"`
	InteractshToken     string `yaml:"interactsh_token,omitempty" json:"interactsh_token,omitempty"`
	TokenTTLMinutes     int    `yaml:"token_ttl_minutes,omitempty" json:"token_ttl_minutes,omitempty"`
}

// PurpleTeamConfig configures SIEM/EDR/WAF inbound telemetry correlation and CVE defensive probes.
type PurpleTeamConfig struct {
	Enabled             bool   `yaml:"enabled" json:"enabled"`
	WebhookSharedSecret string `yaml:"webhook_shared_secret,omitempty" json:"webhook_shared_secret,omitempty"`
	CorrelationWindowS  int    `yaml:"correlation_window_seconds,omitempty" json:"correlation_window_seconds,omitempty"`
}

type SandboxConfig struct {
	Enabled           bool    `yaml:"enabled" json:"enabled"`
	Image             string  `yaml:"image" json:"image"`
	Network           string  `yaml:"network" json:"network"` // none | bridge | egress_enforced | explicitly provisioned network
	EgressMITMEnabled bool    `yaml:"egress_mitm_enabled" json:"egress_mitm_enabled"`
	LandlockEnabled   bool    `yaml:"landlock_enabled,omitempty" json:"landlock_enabled,omitempty"`
	DockerProxyURL    string  `yaml:"docker_proxy_url,omitempty" json:"docker_proxy_url,omitempty"`
	DockerProxyToken  string  `yaml:"docker_proxy_token,omitempty" json:"docker_proxy_token,omitempty"`
	DockerAPIVersion  string  `yaml:"docker_api_version,omitempty" json:"docker_api_version,omitempty"`
	MemoryMiB         int     `yaml:"memory_mib" json:"memory_mib"`
	CPUs              float64 `yaml:"cpus" json:"cpus"`
	PIDs              int     `yaml:"pids" json:"pids"`
}
