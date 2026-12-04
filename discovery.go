package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	gnet "github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

// DiscoveredService represents a listening service found on the host
type DiscoveredService struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Process  string `json:"process"`
	Service  string `json:"service"`
	BindAddr string `json:"bind_addr"`
}

// ServiceDiscoveryPayload is sent to POST /api/ingest/server-services
type ServiceDiscoveryPayload struct {
	Timestamp string              `json:"timestamp"`
	Services  []DiscoveredService `json:"services"`
}

// wellKnownPorts maps common ports to human-readable service names
var wellKnownPorts = map[int]string{
	21:    "FTP",
	22:    "SSH",
	25:    "SMTP",
	53:    "DNS",
	80:    "HTTP",
	110:   "POP3",
	143:   "IMAP",
	443:   "HTTPS",
	465:   "SMTPS",
	587:   "SMTP Submission",
	993:   "IMAPS",
	995:   "POP3S",
	1433:  "MSSQL",
	1521:  "Oracle DB",
	2049:  "NFS",
	3000:  "Dev Server",
	3306:  "MySQL",
	3389:  "RDP",
	5432:  "PostgreSQL",
	5672:  "RabbitMQ",
	5900:  "VNC",
	6379:  "Redis",
	6443:  "Kubernetes API",
	8080:  "HTTP Alt",
	8443:  "HTTPS Alt",
	8888:  "HTTP Alt",
	9090:  "Prometheus",
	9200:  "Elasticsearch",
	9300:  "Elasticsearch Transport",
	11211: "Memcached",
	15672: "RabbitMQ Management",
	27017: "MongoDB",
}

// processNameOverrides maps process binary names to friendlier service labels
var processNameOverrides = map[string]string{
	"postgres":        "PostgreSQL",
	"mysqld":          "MySQL",
	"mariadbd":        "MariaDB",
	"redis-server":    "Redis",
	"mongod":          "MongoDB",
	"nginx":           "Nginx",
	"apache2":         "Apache",
	"httpd":           "Apache",
	"caddy":           "Caddy",
	"haproxy":         "HAProxy",
	"sshd":            "SSH",
	"dockerd":         "Docker",
	"containerd":      "Containerd",
	"kubelet":         "Kubelet",
	"etcd":            "etcd",
	"java":            "Java App",
	"node":            "Node.js",
	"python3":         "Python App",
	"python":          "Python App",
	"php-fpm":         "PHP-FPM",
	"dotnet":          ".NET App",
	"rabbitmq-server": "RabbitMQ",
	"memcached":       "Memcached",
	"prometheus":      "Prometheus",
	"grafana-server":  "Grafana",
	"minio":           "MinIO",
}

// collectServices scans for listening TCP/UDP services using gopsutil
func collectServices() ([]DiscoveredService, error) {
	conns, err := gnet.Connections("inet")
	if err != nil {
		return nil, fmt.Errorf("net.Connections: %w", err)
	}

	// Deduplicate by port — one entry per unique port
	seen := make(map[int]bool)
	var services []DiscoveredService

	for _, c := range conns {
		if c.Status != "LISTEN" {
			continue
		}
		port := int(c.Laddr.Port)
		if port <= 0 || port > 65535 || seen[port] {
			continue
		}
		seen[port] = true

		protocol := "tcp"
		if c.Type == 2 { // SOCK_DGRAM = UDP
			protocol = "udp"
		}

		bindAddr := c.Laddr.IP
		if bindAddr == "" {
			bindAddr = "0.0.0.0"
		}

		processName := resolveProcessName(c.Pid)
		serviceName := resolveServiceName(port, processName)

		services = append(services, DiscoveredService{
			Port:     port,
			Protocol: protocol,
			Process:  processName,
			Service:  serviceName,
			BindAddr: bindAddr,
		})
	}

	return services, nil
}

// resolveProcessName tries to get the process name for a given PID
func resolveProcessName(pid int32) string {
	if pid <= 0 {
		return ""
	}

	// Try /proc/<pid>/comm first (Linux fast path)
	commPath := "/proc/" + strconv.Itoa(int(pid)) + "/comm"
	if data, err := os.ReadFile(commPath); err == nil {
		name := strings.TrimSpace(string(data))
		if name != "" {
			return name
		}
	}

	// Fallback to gopsutil
	p, err := process.NewProcess(pid)
	if err != nil {
		return ""
	}
	name, err := p.Name()
	if err != nil {
		return ""
	}
	return name
}

// resolveServiceName determines a human-friendly label from port or process name
func resolveServiceName(port int, processName string) string {
	// 1. Check process name overrides (most accurate)
	if processName != "" {
		lower := strings.ToLower(processName)
		if label, ok := processNameOverrides[lower]; ok {
			return label
		}
	}

	// 2. Check well-known port map
	if label, ok := wellKnownPorts[port]; ok {
		return label
	}

	// 3. Use process name as-is if available
	if processName != "" {
		return processName
	}

	// 4. Unknown
	return fmt.Sprintf("Port %d", port)
}

// sendServices sends discovered services to the backend
func sendServices(client *http.Client, cfg Config, services []DiscoveredService) error {
	payload := ServiceDiscoveryPayload{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Services:  services,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	endpoint := cfg.BaseURL + "/api/ingest/server-services"
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Agent-Token", cfg.Token)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body)

	if resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		msg := strings.TrimSpace(string(respBody))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("status=%d body=%s", resp.StatusCode, msg)
	}

	return nil
}

// --- Log File Discovery ---

// DiscoveredLogFile represents a .log file found on the server
type DiscoveredLogFile struct {
	Path       string `json:"path"`
	SizeBytes  int64  `json:"size_bytes"`
	ModifiedAt string `json:"modified_at"`
}

// LogDiscoveryPayload is sent to POST /api/ingest/server-log-discovery
type LogDiscoveryPayload struct {
	Files []DiscoveredLogFile `json:"files"`
}

// logScanDirs are the directories to scan for .log files
var logScanDirs = []string{
	"/var/log",
	"/opt",
	"/home",
	"/srv",
	"/tmp",
}

// collectLogFiles scans common directories for .log files
func collectLogFiles() []DiscoveredLogFile {
	var files []DiscoveredLogFile
	seen := make(map[string]bool)

	for _, root := range logScanDirs {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		scanDir(root, 0, 3, &files, seen)
	}

	return files
}

const maxDiscoveredLogFiles = 500

// scanDir recursively scans a directory for .log files up to maxDepth
func scanDir(dir string, depth, maxDepth int, files *[]DiscoveredLogFile, seen map[string]bool) {
	if depth > maxDepth || len(*files) >= maxDiscoveredLogFiles {
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return // skip unreadable dirs (permission denied, etc.)
	}

	for _, entry := range entries {
		path := dir + "/" + entry.Name()

		if entry.IsDir() {
			// Skip common non-useful directories
			name := entry.Name()
			if name == "." || name == ".." || name == ".git" || name == "node_modules" || name == "__pycache__" {
				continue
			}
			scanDir(path, depth+1, maxDepth, files, seen)
			continue
		}

		// Only .log files
		name := entry.Name()
		if !strings.HasSuffix(name, ".log") {
			continue
		}
		// Skip rotated/compressed files
		if strings.HasSuffix(name, ".gz") || strings.HasSuffix(name, ".bz2") || strings.HasSuffix(name, ".xz") {
			continue
		}

		if seen[path] {
			continue
		}
		seen[path] = true

		info, err := entry.Info()
		if err != nil {
			continue
		}

		// Skip empty files
		if info.Size() == 0 {
			continue
		}

		*files = append(*files, DiscoveredLogFile{
			Path:       path,
			SizeBytes:  info.Size(),
			ModifiedAt: info.ModTime().UTC().Format(time.RFC3339),
		})
	}
}

// sendLogDiscovery sends discovered log files to the backend
func sendLogDiscovery(client *http.Client, cfg Config, logFiles []DiscoveredLogFile) error {
	payload := LogDiscoveryPayload{Files: logFiles}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	endpoint := cfg.BaseURL + "/api/ingest/server-log-discovery"
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Agent-Token", cfg.Token)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body)

	if resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		msg := strings.TrimSpace(string(respBody))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("status=%d body=%s", resp.StatusCode, msg)
	}

	return nil
}

// fetchMonitoredLogPaths retrieves the list of enabled log file paths from the backend
func fetchMonitoredLogPaths(client *http.Client, cfg Config) ([]string, error) {
	endpoint := cfg.BaseURL + "/api/servers/me/monitored-logs"
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Agent-Token", cfg.Token)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer drainAndClose(resp.Body)

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("status=%d", resp.StatusCode)
	}

	var result struct {
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	return result.Paths, nil
}
