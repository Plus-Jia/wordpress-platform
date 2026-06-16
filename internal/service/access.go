package service

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"wordpress-platform/internal/config"
)

var (
	serviceTunnelMu sync.Mutex
	serviceTunnels  = map[string]ServiceTunnel{}
)

func GetAccessInfo(namespace string, releaseName string) AccessInfo {
	serviceName := releaseName

	info := AccessInfo{
		Mode:          accessMode(),
		ServiceName:   serviceName,
		AccessCommand: accessCommand(namespace, serviceName),
		TunnelCommand: tunnelCommand(namespace, serviceName),
	}

	switch info.Mode {
	case "ingress":
		return ingressAccessInfo(info, releaseName)
	case "loadbalancer":
		return loadBalancerAccessInfo(info, namespace, serviceName)
	case "nodeport":
		return nodePortAccessInfo(info, namespace, serviceName)
	case "minikube-port-forward":
		return minikubePortForwardAccessInfo(info, namespace, serviceName)
	default:
		return minikubeAccessInfo(info, namespace, serviceName)
	}
}

func minikubeAccessInfo(info AccessInfo, namespace string, serviceName string) AccessInfo {
	// Linux + Docker driver 下，浏览器通常无法直接访问 192.168.49.2:NodePort。
	// 因此 minikube 模式优先启动并复用 minikube service --url 产生的 127.0.0.1 隧道。
	tunnel, err := getServiceTunnel(namespace, serviceName)
	if err == nil {
		info.AccessURL = tunnel.URL
		info.AdminURL = tunnel.URL + "/wp-admin"
		info.AccessURLs = accessURLChoices(AccessURL{
			Label:     "本机",
			AccessURL: tunnel.URL,
			AdminURL:  tunnel.URL + "/wp-admin",
		})
		return info
	}

	info.Error = "failed to start minikube service tunnel: " + err.Error()

	// 保留 NodeIP/NodePort 作为诊断信息，但不把它当成可点击 accessUrl 返回。
	ipResult := runCommand(
		"minikube",
		"ip",
	)

	if ipResult.Error != "" {
		info.Error = info.Error + "; failed to get minikube ip: " + ipResult.Output
		return info
	}

	nodePortResult := runCommand(
		"kubectl",
		"get",
		"svc",
		serviceName,
		"-n",
		namespace,
		"-o",
		"jsonpath={.spec.ports[0].nodePort}",
	)

	if nodePortResult.Error != "" {
		info.Error = info.Error + "; failed to get service nodePort: " + nodePortResult.Output
		return info
	}

	nodeIP := strings.TrimSpace(ipResult.Output)
	nodePort := strings.TrimSpace(nodePortResult.Output)

	if nodeIP == "" || nodePort == "" {
		info.Error = info.Error + "; node ip or node port is empty"
		return info
	}

	info.NodeIP = nodeIP
	info.NodePort = nodePort

	return info
}

func minikubePortForwardAccessInfo(info AccessInfo, namespace string, serviceName string) AccessInfo {
	tunnel, err := getPortForwardTunnel(namespace, serviceName)
	if err != nil {
		info.Error = "failed to start kubectl port-forward: " + err.Error()
		return info
	}

	settings := config.EffectiveSettings()
	hosts := []AccessURL{
		{
			Label:     "本机",
			AccessURL: "http://127.0.0.1:" + tunnel.LocalPort,
			AdminURL:  "http://127.0.0.1:" + tunnel.LocalPort + "/wp-admin",
		},
	}
	for _, ip := range detectLocalIPv4s() {
		url := "http://" + ip + ":" + tunnel.LocalPort
		hosts = append(hosts, AccessURL{
			Label:     "局域网 " + ip,
			AccessURL: url,
			AdminURL:  url + "/wp-admin",
		})
	}
	if settings.PortForwardHost != "" && settings.PortForwardHost != "0.0.0.0" {
		url := "http://" + settings.PortForwardHost + ":" + tunnel.LocalPort
		hosts = append(hosts, AccessURL{
			Label:     "自定义 " + settings.PortForwardHost,
			AccessURL: url,
			AdminURL:  url + "/wp-admin",
		})
	}

	hosts = accessURLChoices(hosts...)
	primary := primaryAccessURL(hosts)

	info.Hostname = primaryHost(primary.AccessURL)
	info.LocalPort = tunnel.LocalPort
	info.AccessURL = primary.AccessURL
	info.AdminURL = primary.AdminURL
	info.AccessURLs = hosts
	info.TunnelCommand = tunnel.Command
	return info
}

func ingressAccessInfo(info AccessInfo, releaseName string) AccessInfo {
	blogID := strings.TrimPrefix(releaseName, "wordpress-")
	hostname := wordpressHostname(blogID)
	info.Hostname = hostname

	if hostname == "" {
		info.Error = "BASE_DOMAIN is required when ACCESS_MODE=ingress"
		return info
	}

	info.AccessURL = urlScheme() + "://" + hostname
	info.AdminURL = info.AccessURL + "/wp-admin"
	info.AccessURLs = accessURLChoices(AccessURL{
		Label:     "域名",
		AccessURL: info.AccessURL,
		AdminURL:  info.AdminURL,
	})
	return info
}

func nodePortAccessInfo(info AccessInfo, namespace string, serviceName string) AccessInfo {
	nodeIP := config.EffectiveSettings().NodeIP
	if nodeIP == "" {
		nodeResult := runCommand(
			"kubectl",
			"get",
			"nodes",
			"-o",
			"jsonpath={.items[0].status.addresses[?(@.type==\"ExternalIP\")].address}",
		)
		if nodeResult.Error == "" {
			nodeIP = strings.TrimSpace(nodeResult.Output)
		}
		if nodeIP == "" {
			nodeResult = runCommand(
				"kubectl",
				"get",
				"nodes",
				"-o",
				"jsonpath={.items[0].status.addresses[?(@.type==\"InternalIP\")].address}",
			)
			if nodeResult.Error != "" {
				info.Error = "failed to get node ip: " + nodeResult.Output
				return info
			}
			nodeIP = strings.TrimSpace(nodeResult.Output)
		}
	}

	nodePortResult := runCommand(
		"kubectl",
		"get",
		"svc",
		serviceName,
		"-n",
		namespace,
		"-o",
		"jsonpath={.spec.ports[0].nodePort}",
	)

	if nodePortResult.Error != "" {
		info.Error = "failed to get service nodePort: " + nodePortResult.Output
		return info
	}

	nodePort := strings.TrimSpace(nodePortResult.Output)
	if nodeIP == "" || nodePort == "" {
		info.Error = "node ip or node port is empty"
		return info
	}

	info.NodeIP = nodeIP
	info.NodePort = nodePort
	info.AccessURL = "http://" + nodeIP + ":" + nodePort
	info.AdminURL = info.AccessURL + "/wp-admin"
	info.AccessURLs = accessURLChoices(AccessURL{
		Label:     "NodePort",
		AccessURL: info.AccessURL,
		AdminURL:  info.AdminURL,
	})
	return info
}

func loadBalancerAccessInfo(info AccessInfo, namespace string, serviceName string) AccessInfo {
	hostResult := runCommand(
		"kubectl",
		"get",
		"svc",
		serviceName,
		"-n",
		namespace,
		"-o",
		"jsonpath={.status.loadBalancer.ingress[0].hostname}",
	)
	host := strings.TrimSpace(hostResult.Output)

	if host == "" {
		ipResult := runCommand(
			"kubectl",
			"get",
			"svc",
			serviceName,
			"-n",
			namespace,
			"-o",
			"jsonpath={.status.loadBalancer.ingress[0].ip}",
		)
		if ipResult.Error != "" {
			info.Error = "failed to get load balancer address: " + ipResult.Output
			return info
		}
		host = strings.TrimSpace(ipResult.Output)
	}

	if host == "" {
		info.Error = "load balancer address is pending"
		return info
	}

	info.Hostname = host
	info.AccessURL = "http://" + host
	info.AdminURL = info.AccessURL + "/wp-admin"
	info.AccessURLs = accessURLChoices(AccessURL{
		Label:     "LoadBalancer",
		AccessURL: info.AccessURL,
		AdminURL:  info.AdminURL,
	})
	return info
}

func accessMode() string {
	return config.EffectiveSettings().AccessMode
}

func urlScheme() string {
	return config.EffectiveSettings().URLScheme
}

func wordpressHostname(blogID string) string {
	baseDomain := config.EffectiveSettings().BaseDomain
	if baseDomain == "" {
		return ""
	}
	return blogID + "." + strings.TrimPrefix(baseDomain, ".")
}

func accessCommand(namespace string, serviceName string) string {
	switch accessMode() {
	case "ingress":
		return "kubectl get ingress -n " + namespace
	case "minikube-port-forward":
		return "kubectl port-forward --address " + config.EffectiveSettings().PortForwardBindAddress + " -n " + namespace + " svc/" + serviceName + " <localPort>:80"
	case "loadbalancer", "nodeport":
		return "kubectl get svc " + serviceName + " -n " + namespace
	default:
		return "minikube service " + serviceName + " -n " + namespace
	}
}

func tunnelCommand(namespace string, serviceName string) string {
	switch accessMode() {
	case "minikube":
		return "minikube service " + serviceName + " -n " + namespace + " --url"
	case "minikube-port-forward":
		return "kubectl port-forward --address " + config.EffectiveSettings().PortForwardBindAddress + " -n " + namespace + " svc/" + serviceName + " <localPort>:80"
	default:
		return ""
	}
}

func serviceValues() map[string]any {
	switch accessMode() {
	case "loadbalancer":
		return map[string]any{"type": "LoadBalancer"}
	case "ingress":
		return map[string]any{"type": "ClusterIP"}
	default:
		return map[string]any{"type": "NodePort"}
	}
}

func ingressValues(blogID string) map[string]any {
	hostname := wordpressHostname(blogID)
	enabled := accessMode() == "ingress" && hostname != ""
	values := map[string]any{
		"enabled":  enabled,
		"hostname": hostname,
	}

	ingressClass := config.EffectiveSettings().IngressClassName
	if ingressClass != "" {
		values["ingressClassName"] = ingressClass
	}

	if urlScheme() == "https" {
		values["tls"] = true
	}

	return values
}

func getServiceTunnel(namespace string, serviceName string) (ServiceTunnel, error) {
	key := namespace + "/" + serviceName

	serviceTunnelMu.Lock()
	if tunnel, ok := serviceTunnels[key]; ok {
		serviceTunnelMu.Unlock()
		return tunnel, nil
	}
	serviceTunnelMu.Unlock()

	// minikube service --url 必须保持进程运行；进程退出后 127.0.0.1 转发端口也会失效。
	command := "minikube service " + serviceName + " -n " + namespace + " --url"
	cmd := exec.Command(
		"minikube",
		"service",
		serviceName,
		"-n",
		namespace,
		"--url",
	)
	cmd.Env = os.Environ()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ServiceTunnel{}, err
	}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return ServiceTunnel{}, err
	}

	if err := cmd.Start(); err != nil {
		return ServiceTunnel{}, err
	}

	urlCh := make(chan string, 1)
	waitCh := make(chan error, 1)
	var stderrBuf bytes.Buffer
	var stderrMu sync.Mutex

	scanURLs := func(reader io.Reader, captureError bool) {
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if captureError && line != "" {
				stderrMu.Lock()
				stderrBuf.WriteString(line)
				stderrBuf.WriteString("\n")
				stderrMu.Unlock()
			}
			if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
				select {
				case urlCh <- line:
				default:
				}
			}
		}
	}

	go scanURLs(stdout, false)
	go scanURLs(stderr, true)
	go func() {
		waitCh <- cmd.Wait()
	}()

	select {
	case url := <-urlCh:
		tunnel := ServiceTunnel{
			Command: command,
			URL:     url,
		}

		serviceTunnelMu.Lock()
		serviceTunnels[key] = tunnel
		serviceTunnelMu.Unlock()

		go func() {
			if err := <-waitCh; err != nil {
				fmt.Fprintf(os.Stderr, "minikube service tunnel exited: %v\n", err)
			}
			serviceTunnelMu.Lock()
			delete(serviceTunnels, key)
			serviceTunnelMu.Unlock()
		}()

		return tunnel, nil
	case err := <-waitCh:
		_ = cmd.Process.Kill()
		stderrMu.Lock()
		stderrText := strings.TrimSpace(stderrBuf.String())
		stderrMu.Unlock()
		if stderrText != "" {
			return ServiceTunnel{}, fmt.Errorf("%s", stderrText)
		}
		if err != nil {
			return ServiceTunnel{}, err
		}
		return ServiceTunnel{}, fmt.Errorf("minikube service did not return a URL")
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		return ServiceTunnel{}, fmt.Errorf("timed out waiting for minikube service URL")
	}
}

func getPortForwardTunnel(namespace string, serviceName string) (ServiceTunnel, error) {
	key := "port-forward/" + namespace + "/" + serviceName

	serviceTunnelMu.Lock()
	if tunnel, ok := serviceTunnels[key]; ok {
		serviceTunnelMu.Unlock()
		return tunnel, nil
	}
	serviceTunnelMu.Unlock()

	settings := config.EffectiveSettings()
	startPort := settings.PortForwardStartPort + stablePortOffset(namespace+"/"+serviceName)
	var lastErr error

	for port := startPort; port < startPort+30 && port <= 65535; port++ {
		tunnel, err := startPortForward(namespace, serviceName, settings.PortForwardBindAddress, port)
		if err == nil {
			serviceTunnelMu.Lock()
			serviceTunnels[key] = tunnel
			serviceTunnelMu.Unlock()
			return tunnel, nil
		}
		lastErr = err
	}

	if lastErr != nil {
		return ServiceTunnel{}, lastErr
	}
	return ServiceTunnel{}, fmt.Errorf("no available local port")
}

func startPortForward(namespace string, serviceName string, bindAddress string, localPort int) (ServiceTunnel, error) {
	localPortText := strconv.Itoa(localPort)
	command := "kubectl port-forward --address " + bindAddress + " -n " + namespace + " svc/" + serviceName + " " + localPortText + ":80"
	cmd := exec.Command(
		"kubectl",
		"port-forward",
		"--address", bindAddress,
		"-n", namespace,
		"svc/"+serviceName,
		localPortText+":80",
	)
	cmd.Env = os.Environ()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ServiceTunnel{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return ServiceTunnel{}, err
	}
	if err := cmd.Start(); err != nil {
		return ServiceTunnel{}, err
	}

	readyCh := make(chan struct{}, 1)
	waitCh := make(chan error, 1)
	var outputBuf bytes.Buffer
	var outputMu sync.Mutex

	scanOutput := func(reader io.Reader) {
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line != "" {
				outputMu.Lock()
				outputBuf.WriteString(line)
				outputBuf.WriteString("\n")
				outputMu.Unlock()
			}
			if strings.Contains(line, "Forwarding from") {
				select {
				case readyCh <- struct{}{}:
				default:
				}
			}
		}
	}

	go scanOutput(stdout)
	go scanOutput(stderr)
	go func() {
		waitCh <- cmd.Wait()
	}()

	select {
	case <-readyCh:
		tunnel := ServiceTunnel{
			Command:   command,
			URL:       "http://127.0.0.1:" + localPortText,
			LocalPort: localPortText,
		}

		go func() {
			if err := <-waitCh; err != nil {
				fmt.Fprintf(os.Stderr, "kubectl port-forward exited: %v\n", err)
			}
			serviceTunnelMu.Lock()
			delete(serviceTunnels, "port-forward/"+namespace+"/"+serviceName)
			serviceTunnelMu.Unlock()
		}()

		return tunnel, nil
	case err := <-waitCh:
		_ = cmd.Process.Kill()
		outputMu.Lock()
		outputText := strings.TrimSpace(outputBuf.String())
		outputMu.Unlock()
		if outputText != "" {
			return ServiceTunnel{}, fmt.Errorf("%s", outputText)
		}
		if err != nil {
			return ServiceTunnel{}, err
		}
		return ServiceTunnel{}, fmt.Errorf("kubectl port-forward exited before becoming ready")
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		return ServiceTunnel{}, fmt.Errorf("timed out waiting for kubectl port-forward")
	}
}

func stablePortOffset(value string) int {
	sum := 0
	for _, char := range value {
		sum = (sum*31 + int(char)) % 1000
	}
	return sum
}

func detectLocalIPv4() string {
	ips := detectLocalIPv4s()
	if len(ips) == 0 {
		return ""
	}
	return ips[0]
}

func detectLocalIPv4s() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch value := addr.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			ip = ip.To4()
			if ip == nil {
				continue
			}
			if ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			ips = append(ips, ip.String())
		}
	}

	return ips
}

func accessURLChoices(choices ...AccessURL) []AccessURL {
	seen := map[string]bool{}
	var unique []AccessURL

	for _, choice := range choices {
		if choice.AccessURL == "" || seen[choice.AccessURL] {
			continue
		}
		if choice.AdminURL == "" {
			choice.AdminURL = strings.TrimRight(choice.AccessURL, "/") + "/wp-admin"
		}
		if choice.Label == "" {
			choice.Label = "访问"
		}
		seen[choice.AccessURL] = true
		unique = append(unique, choice)
	}

	return unique
}

func primaryAccessURL(choices []AccessURL) AccessURL {
	for _, choice := range choices {
		if strings.Contains(choice.Label, "自定义") {
			return choice
		}
	}
	for _, choice := range choices {
		if strings.Contains(choice.Label, "局域网") {
			return choice
		}
	}
	if len(choices) > 0 {
		return choices[0]
	}
	return AccessURL{}
}

func primaryHost(rawURL string) string {
	hostPort := strings.TrimPrefix(rawURL, "http://")
	hostPort = strings.TrimPrefix(hostPort, "https://")
	hostPort = strings.TrimSuffix(hostPort, "/wp-admin")
	host, _, err := net.SplitHostPort(hostPort)
	if err == nil {
		return host
	}
	if index := strings.Index(hostPort, "/"); index >= 0 {
		hostPort = hostPort[:index]
	}
	return hostPort
}
