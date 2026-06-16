package service

type CreateBlogRequest struct {
	BlogID        string `json:"blogId"`
	BlogName      string `json:"blogName"`
	AdminUsername string `json:"adminUsername"`
	AdminPassword string `json:"adminPassword"`
	AdminEmail    string `json:"adminEmail"`
	WordPressSize string `json:"wordpressSize"`
	MariaDBSize   string `json:"mariadbSize"`
}

type CommandResult struct {
	Command string `json:"command"`
	Output  string `json:"output"`
	Error   string `json:"error,omitempty"`
}

type BlogResponse struct {
	BlogID      string          `json:"blogId"`
	Namespace   string          `json:"namespace"`
	ReleaseName string          `json:"releaseName"`
	ValuesFile  string          `json:"valuesFile"`
	Access      AccessInfo      `json:"access"`
	Results     []CommandResult `json:"results"`
}

type BlogStatusResponse struct {
	BlogID      string          `json:"blogId"`
	Namespace   string          `json:"namespace"`
	ReleaseName string          `json:"releaseName"`
	HelmStatus  CommandResult   `json:"helmStatus"`
	Pods        CommandResult   `json:"pods"`
	PVCs        CommandResult   `json:"pvcs"`
	Services    CommandResult   `json:"services"`
	Access      AccessInfo      `json:"access"`
	Results     []CommandResult `json:"results"`
}

type DeleteBlogResponse struct {
	BlogID      string          `json:"blogId"`
	Namespace   string          `json:"namespace"`
	ReleaseName string          `json:"releaseName"`
	DeleteData  bool            `json:"deleteData"`
	Message     string          `json:"message"`
	Results     []CommandResult `json:"results"`
}

type StartBlogResponse struct {
	BlogID      string          `json:"blogId"`
	Namespace   string          `json:"namespace"`
	ReleaseName string          `json:"releaseName"`
	Message     string          `json:"message"`
	Access      AccessInfo      `json:"access"`
	Results     []CommandResult `json:"results"`
}

type DatabaseExportResponse struct {
	BlogID      string          `json:"blogId"`
	Namespace   string          `json:"namespace"`
	ReleaseName string          `json:"releaseName"`
	BackupFile  string          `json:"backupFile"`
	DownloadURL string          `json:"downloadUrl"`
	Message     string          `json:"message"`
	Results     []CommandResult `json:"results"`
}

type DatabaseImportRequest struct {
	BackupFile string `json:"backupFile"`
}

type DatabaseImportResponse struct {
	BlogID      string          `json:"blogId"`
	Namespace   string          `json:"namespace"`
	ReleaseName string          `json:"releaseName"`
	BackupFile  string          `json:"backupFile"`
	Access      AccessInfo      `json:"access"`
	Message     string          `json:"message"`
	Results     []CommandResult `json:"results"`
}

type FullBackupResponse struct {
	BlogID      string          `json:"blogId"`
	Namespace   string          `json:"namespace"`
	ReleaseName string          `json:"releaseName"`
	BackupFile  string          `json:"backupFile"`
	DownloadURL string          `json:"downloadUrl"`
	Components  []string        `json:"components"`
	Message     string          `json:"message"`
	Results     []CommandResult `json:"results"`
}

type FullBackupImportRequest struct {
	BackupFile string `json:"backupFile"`
}

type FullBackupImportResponse struct {
	BlogID      string          `json:"blogId"`
	Namespace   string          `json:"namespace"`
	ReleaseName string          `json:"releaseName"`
	BackupFile  string          `json:"backupFile"`
	Access      AccessInfo      `json:"access"`
	Components  []string        `json:"components"`
	Message     string          `json:"message"`
	Results     []CommandResult `json:"results"`
}

type FullBackupManifest struct {
	Version      int      `json:"version"`
	SourceBlogID string   `json:"sourceBlogId"`
	CreatedAt    string   `json:"createdAt"`
	DatabaseFile string   `json:"databaseFile"`
	UploadsFile  string   `json:"uploadsFile"`
	Components   []string `json:"components"`
}

type ListBlogsResponse struct {
	Count int            `json:"count"`
	Blogs []BlogListItem `json:"blogs"`
}

type BlogListItem struct {
	BlogID       string      `json:"blogId"`
	Namespace    string      `json:"namespace"`
	ReleaseName  string      `json:"releaseName"`
	HelmDeployed bool        `json:"helmDeployed"`
	Runtime      BlogRuntime `json:"runtime"`
	Access       AccessInfo  `json:"access"`
}

type BlogRuntime struct {
	Status         string         `json:"status"`
	Progress       int            `json:"progress"`
	Ready          bool           `json:"ready"`
	WordPressReady bool           `json:"wordpressReady"`
	MariaDBReady   bool           `json:"mariadbReady"`
	WordPress      WorkloadStatus `json:"wordpress"`
	MariaDB        WorkloadStatus `json:"mariadb"`
}

type WorkloadStatus struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Desired int    `json:"desired"`
	Ready   int    `json:"ready"`
	Error   string `json:"error,omitempty"`
}

type AccessInfo struct {
	Mode          string      `json:"mode"`
	ServiceName   string      `json:"serviceName"`
	Hostname      string      `json:"hostname,omitempty"`
	NodeIP        string      `json:"nodeIp,omitempty"`
	NodePort      string      `json:"nodePort,omitempty"`
	LocalPort     string      `json:"localPort,omitempty"`
	AccessURL     string      `json:"accessUrl,omitempty"`
	AdminURL      string      `json:"adminUrl,omitempty"`
	AccessURLs    []AccessURL `json:"accessUrls,omitempty"`
	AccessCommand string      `json:"accessCommand"`
	TunnelCommand string      `json:"tunnelCommand,omitempty"`
	Error         string      `json:"error,omitempty"`
}

type AccessURL struct {
	Label     string `json:"label"`
	AccessURL string `json:"accessUrl"`
	AdminURL  string `json:"adminUrl"`
}

type ServiceTunnel struct {
	Command   string
	URL       string
	LocalPort string
}

type KubeNamespaceList struct {
	Items []KubeNamespaceItem `json:"items"`
}

type KubeNamespaceItem struct {
	Metadata KubeMetadata `json:"metadata"`
}

type KubeMetadata struct {
	Name string `json:"name"`
}
