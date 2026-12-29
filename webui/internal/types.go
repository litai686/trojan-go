package internal

import "time"

type RouterConfig struct {
	Enabled bool     `json:"enabled"`
	Bypass  []string `json:"bypass,omitempty"`
}

type ServerConfig struct {
	LocalAddr        string       `json:"local_addr"`
	LocalPort        int          `json:"local_port"`
	RemoteAddr       string       `json:"remote_addr"`
	RemotePort       int          `json:"remote_port"`
	DisableHTTPCheck bool         `json:"disable_http_check"`
	LogLevel         int          `json:"log_level"`
	LogRetentionDays int          `json:"log_retention_days"`
	SNI              string       `json:"sni"`
	ALPN             []string     `json:"alpn"`
	Router           RouterConfig `json:"router"`
}

type Certificate struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	CertPEM   string   `json:"-"`
	KeyPEM    string   `json:"-"`
	NotAfter  int64    `json:"notAfter"`
	SANs      []string `json:"sans"`
	CreatedAt int64    `json:"createdAt"`
}

type CertificateSummary struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	NotAfter  int64    `json:"notAfter"`
	SANs      []string `json:"sans"`
	CreatedAt int64    `json:"createdAt"`
	Active    bool     `json:"active"`
	Expiring  bool     `json:"expiring"`
}

type Client struct {
	Hash           string   `json:"hash"`
	Username       string   `json:"username"`
	Quota          int64    `json:"quota"`
	Download       int64    `json:"download"`
	Upload         int64    `json:"upload"`
	SpeedDown      uint64   `json:"speedDown"`
	SpeedUp        uint64   `json:"speedUp"`
	IPCurrent      int      `json:"ipCurrent"`
	IPLimit        int      `json:"ipLimit"`
	IPList         []string `json:"ipList"`
	SpeedLimitDown uint64   `json:"speedLimitDown"`
	SpeedLimitUp   uint64   `json:"speedLimitUp"`
	Online         bool     `json:"online"`
	Note           string   `json:"note"`
}

type ClientInput struct {
	Username       string `json:"username"`
	Password       string `json:"password"`
	Quota          int64  `json:"quota"`
	IPLimit        int    `json:"ipLimit"`
	SpeedLimitUp   uint64 `json:"speedLimitUp"`
	SpeedLimitDown uint64 `json:"speedLimitDown"`
	Note           string `json:"note"`
}

type ProfileConfig struct {
	ServerAddr string `json:"serverAddr"`
	ServerPort int    `json:"serverPort"`
	Password   string `json:"password"`
	SNI        string `json:"sni"`
	LocalAddr  string `json:"localAddr"`
	LocalPort  int    `json:"localPort"`
	Mux        bool   `json:"mux"`
	Router     bool   `json:"router"`
	VerifyTLS  bool   `json:"verifyTls"`
	LogLevel   int    `json:"logLevel"`
}

type Profile struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Config    ProfileConfig `json:"config"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

type Settings struct {
	AutoStart        bool     `json:"autoStart"`
	AutoCheckUpdate  bool     `json:"autoCheckUpdate"`
	MaxLogLines      int      `json:"maxLogLines"`
	Theme            string   `json:"theme"`
	BinaryPath       string   `json:"binaryPath"`
	LastProfileID    string   `json:"lastProfileId"`
	UpdateChannel    string   `json:"updateChannel"`
	UpdateRepository string   `json:"updateRepository"`
	DirectSites      []string `json:"directSites"`
	LogRetentionDays int      `json:"logRetentionDays"`
}

type RuntimeState struct {
	Status      string `json:"status"`
	ProfileID   string `json:"profileId"`
	ProfileName string `json:"profileName"`
	Pid         int    `json:"pid"`
	StartedAt   int64  `json:"startedAt"`
	LocalAddr   string `json:"localAddr"`
	ServerAddr  string `json:"serverAddr"`
	BinaryPath  string `json:"binaryPath"`
	LastError   string `json:"lastError"`
}

type LogEntry struct {
	ID     int64  `json:"id"`
	TS     int64  `json:"ts"`
	Level  string `json:"level"`
	Stream string `json:"stream"`
	Source string `json:"source"`
	Text   string `json:"text"`
}

type VersionInfo struct {
	AppVersion    string `json:"appVersion"`
	TrojanVersion string `json:"trojanVersion"`
	Commit        string `json:"commit"`
	BuildTime     string `json:"buildTime"`
	GoVersion     string `json:"goVersion"`
	Platform      string `json:"platform"`
	WailsVersion  string `json:"wailsVersion"`
	DataDir       string `json:"dataDir"`
	InstallDir    string `json:"installDir"`
	BinaryPath    string `json:"binaryPath"`
}

type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	Available      bool   `json:"available"`
	Name           string `json:"name"`
	Notes          string `json:"notes"`
	PublishedAt    string `json:"publishedAt"`
	AssetName      string `json:"assetName"`
	AssetSize      int64  `json:"assetSize"`
	HTMLURL        string `json:"htmlUrl"`
}
