package config

import (
	"os"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

const settingsFile = "config.yaml"

type Config struct {
	Host     string
	Port     string
	Settings Settings
}

type Settings struct {
	AccessMode             string `json:"accessMode" yaml:"accessMode"`
	BaseDomain             string `json:"baseDomain" yaml:"baseDomain"`
	URLScheme              string `json:"urlScheme" yaml:"urlScheme"`
	IngressClassName       string `json:"ingressClassName" yaml:"ingressClassName"`
	NodeIP                 string `json:"nodeIp" yaml:"nodeIp"`
	PortForwardHost        string `json:"portForwardHost" yaml:"portForwardHost"`
	PortForwardBindAddress string `json:"portForwardBindAddress" yaml:"portForwardBindAddress"`
	PortForwardStartPort   int    `json:"portForwardStartPort" yaml:"portForwardStartPort"`
}

var settingsMu sync.Mutex

func DefaultSettings() Settings {
	return Settings{
		AccessMode:             "minikube",
		URLScheme:              "http",
		PortForwardBindAddress: "0.0.0.0",
		PortForwardStartPort:   18080,
	}
}

func Load() Config {
	settings := EffectiveSettings()

	host := os.Getenv("HOST")
	if host == "" {
		// 默认监听 IPv4，避免只绑定到 [::1] 时 127.0.0.1 无法访问。
		host = "0.0.0.0"
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	return Config{
		Host:     host,
		Port:     port,
		Settings: settings,
	}
}

func (c Config) ListenAddr() string {
	return c.Host + ":" + c.Port
}

func EffectiveSettings() Settings {
	settings := LoadSettings()

	if value := strings.TrimSpace(os.Getenv("ACCESS_MODE")); value != "" {
		settings.AccessMode = value
	}
	if value := strings.TrimSpace(os.Getenv("BASE_DOMAIN")); value != "" {
		settings.BaseDomain = value
	}
	if value := strings.TrimSpace(os.Getenv("URL_SCHEME")); value != "" {
		settings.URLScheme = value
	}
	if value := strings.TrimSpace(os.Getenv("INGRESS_CLASS_NAME")); value != "" {
		settings.IngressClassName = value
	}
	if value := strings.TrimSpace(os.Getenv("NODE_IP")); value != "" {
		settings.NodeIP = value
	}
	if value := strings.TrimSpace(os.Getenv("PORT_FORWARD_HOST")); value != "" {
		settings.PortForwardHost = value
	}
	if value := strings.TrimSpace(os.Getenv("PORT_FORWARD_BIND_ADDRESS")); value != "" {
		settings.PortForwardBindAddress = value
	}
	if value := strings.TrimSpace(os.Getenv("PORT_FORWARD_START_PORT")); value != "" {
		if port, err := strconv.Atoi(value); err == nil {
			settings.PortForwardStartPort = port
		}
	}

	return normalizeSettings(settings)
}

func LoadSettings() Settings {
	settingsMu.Lock()
	defer settingsMu.Unlock()

	settings := DefaultSettings()
	data, err := os.ReadFile(settingsFile)
	if err != nil {
		return settings
	}
	if err := yaml.Unmarshal(data, &settings); err != nil {
		return DefaultSettings()
	}

	return normalizeSettings(settings)
}

func SaveSettings(settings Settings) (Settings, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()

	settings = normalizeSettings(settings)
	data, err := yaml.Marshal(settings)
	if err != nil {
		return Settings{}, err
	}
	if err := os.WriteFile(settingsFile, data, 0600); err != nil {
		return Settings{}, err
	}

	return settings, nil
}

func normalizeSettings(settings Settings) Settings {
	settings.AccessMode = strings.ToLower(strings.TrimSpace(settings.AccessMode))
	switch settings.AccessMode {
	case "minikube", "minikube-port-forward", "ingress", "nodeport", "loadbalancer":
	default:
		settings.AccessMode = "minikube"
	}

	settings.BaseDomain = strings.TrimSpace(settings.BaseDomain)
	settings.URLScheme = strings.ToLower(strings.TrimSpace(settings.URLScheme))
	if settings.URLScheme == "" {
		settings.URLScheme = "http"
	}
	if settings.URLScheme != "http" && settings.URLScheme != "https" {
		settings.URLScheme = "http"
	}
	settings.IngressClassName = strings.TrimSpace(settings.IngressClassName)
	settings.NodeIP = strings.TrimSpace(settings.NodeIP)
	settings.PortForwardHost = strings.TrimSpace(settings.PortForwardHost)
	settings.PortForwardBindAddress = strings.TrimSpace(settings.PortForwardBindAddress)
	if settings.PortForwardBindAddress == "" {
		settings.PortForwardBindAddress = "0.0.0.0"
	}
	if settings.PortForwardStartPort < 1024 || settings.PortForwardStartPort > 65000 {
		settings.PortForwardStartPort = 18080
	}

	return settings
}
