package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kardianos/service"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/mem"
	gnet "github.com/shirou/gopsutil/v3/net"
)

// Version is set at build time via ldflags:
// go build -ldflags "-X main.Version=v1.2.42"
var Version = "dev"

type Config struct {
	BaseURL  string
	Token    string
	Interval time.Duration
	Timeout  time.Duration
}

type MetricPayload struct {
	Timestamp string  `json:"timestamp"`
	CPU       float64 `json:"cpu"`
	Mem       float64 `json:"mem"`
	Disk      float64 `json:"disk"`
	NetIn     int64   `json:"net_in"`
	NetOut    int64   `json:"net_out"`
}

type NetIfaceMetric struct {
	Iface      string `json:"iface"`
	BytesIn    int64  `json:"bytes_in"`
	BytesOut   int64  `json:"bytes_out"`
	PacketsIn  int64  `json:"packets_in"`
	PacketsOut int64  `json:"packets_out"`
	ErrorsIn   int64  `json:"errors_in"`
	ErrorsOut  int64  `json:"errors_out"`
}

type NetIfacePayload struct {
	Timestamp  string           `json:"timestamp"`
	Interfaces []NetIfaceMetric `json:"interfaces"`
}

type NetTotals struct {
	In  uint64
	Out uint64
}

const (
	serviceName        = "omnipulse-agent"
	serviceDisplayName = "OmniPulse Agent"
	serviceDescription = "OmniPulse Agent metrics collector"
)

type program struct {
	cfg    Config
	logger *log.Logger
	stopCh chan struct{}
}

func (p *program) Start(s service.Service) error {
	if p.stopCh == nil {
		p.stopCh = make(chan struct{})
	}
	go runAgent(p.cfg, p.logger, p.stopCh)
	return nil
}

func (p *program) Stop(s service.Service) error {
	if p.stopCh != nil {
		close(p.stopCh)
	}
	return nil
}

func main() {
	logger := log.New(os.Stdout, "omnipulse-agent: ", log.LstdFlags)
	if len(os.Args) > 1 {
		cmd := os.Args[1]
		if cmd == "version" || cmd == "-version" || cmd == "--version" || cmd == "-v" {
			fmt.Printf("omnipulse-agent %s\n", Version)
			return
		}
		if cmd == "test" {
			runTestCommand(os.Args[2:], logger)
			return
		}
		if cmd == "run" {
			cfg, err := loadConfig(os.Args[2:])
			if err != nil {
				logger.Fatal(err)
			}
			runAgent(cfg, logger, nil)
			return
		}
		if isServiceCommand(cmd) {
			if err := handleServiceCommand(cmd, os.Args[2:], logger); err != nil {
				logger.Fatal(err)
			}
			return
		}
	}

	cfg, err := loadConfig(os.Args[1:])
	if err != nil {
		logger.Fatal(err)
	}

	if service.Interactive() {
		runAgent(cfg, logger, nil)
		return
	}

	prg := &program{cfg: cfg, logger: logger, stopCh: make(chan struct{})}
	svcCfg := &service.Config{
		Name:        serviceName,
		DisplayName: serviceDisplayName,
		Description: serviceDescription,
	}
	svc, err := service.New(prg, svcCfg)
	if err != nil {
		logger.Fatal(err)
	}
	if err := svc.Run(); err != nil {
		logger.Fatal(err)
	}
}

// runTestCommand verifies connection to backend by sending test metrics
func runTestCommand(args []string, logger *log.Logger) {
	fmt.Println("🧪 OmniPulse Agent Connection Test")
	fmt.Println("===================================")

	cfg, err := loadConfig(args)
	if err != nil {
		fmt.Printf("❌ Configuration Error: %v\n", err)
		fmt.Println("\nUsage: omnipulse-agent test --url <OMNIPULSE_URL> --token <AGENT_TOKEN>")
		os.Exit(1)
	}

	fmt.Printf("📡 Backend URL: %s\n", cfg.BaseURL)
	fmt.Println("🔑 Token: [REDACTED]")
	fmt.Println()

	client := &http.Client{Timeout: cfg.Timeout}

	// Test 1: Collect and send metrics
	fmt.Print("1. Collecting system metrics... ")
	payload, _, _, warn := collectMetrics(NetTotals{}, false)
	if warn != nil {
		fmt.Printf("⚠️  (with warnings: %v)\n", warn)
	} else {
		fmt.Println("✅")
	}
	fmt.Printf("   CPU: %.1f%% | Memory: %.1f%% | Disk: %.1f%%\n", payload.CPU, payload.Mem, payload.Disk)

	fmt.Print("2. Sending metrics to backend... ")
	if err := sendMetrics(client, cfg, payload); err != nil {
		fmt.Printf("❌ Failed: %v\n", err)
	} else {
		fmt.Println("✅ Success!")
	}

	// Test 2: Collect and send facts
	fmt.Print("3. Collecting system facts... ")
	facts, err := collectFacts()
	if err != nil {
		fmt.Printf("❌ Failed: %v\n", err)
	} else {
		fmt.Println("✅")
		fmt.Printf("   Hostname: %s | OS: %s %s | Cores: %d\n", facts.Hostname, facts.OSName, facts.OSVersion, facts.CPUCores)
	}

	fmt.Print("4. Sending facts to backend... ")
	if err := sendFacts(client, cfg, facts); err != nil {
		fmt.Printf("❌ Failed: %v\n", err)
	} else {
		fmt.Println("✅ Success!")
	}

	// Test 3: Collect and send inventory
	fmt.Print("5. Collecting system inventory... ")
	inventory, err := collectInventory()
	if err != nil {
		fmt.Printf("❌ Failed: %v\n", err)
	} else {
		fmt.Printf("✅ Found %d packages, %d services\n", len(inventory.Packages), len(inventory.SystemdServices))
	}

	fmt.Print("6. Sending inventory to backend... ")
	if err := sendInventory(client, cfg, inventory); err != nil {
		fmt.Printf("❌ Failed: %v\n", err)
	} else {
		fmt.Println("✅ Success!")
	}

	// Test 4: Collect and send services
	fmt.Print("7. Discovering listening services... ")
	services, err := collectServices()
	if err != nil {
		fmt.Printf("❌ Failed: %v\n", err)
	} else {
		fmt.Printf("✅ Found %d services\n", len(services))
		for _, svc := range services {
			fmt.Printf("   :%d %s (%s) [%s]\n", svc.Port, svc.Service, svc.Process, svc.BindAddr)
		}
	}

	fmt.Print("8. Sending services to backend... ")
	if err := sendServices(client, cfg, services); err != nil {
		fmt.Printf("❌ Failed: %v\n", err)
	} else {
		fmt.Println("✅ Success!")
	}

	fmt.Println()
	fmt.Println("===================================")
	fmt.Println("✅ Connection test completed!")
	fmt.Println("If all tests passed, your agent is ready to run.")
	fmt.Println("\nTo start the agent as a service:")
	fmt.Printf("  sudo omnipulse-agent install --url %s --token <TOKEN>\n", cfg.BaseURL)
	fmt.Println("  sudo omnipulse-agent start")
}

func isServiceCommand(cmd string) bool {
	switch cmd {
	case "install", "start", "stop", "restart", "uninstall":
		return true
	default:
		return false
	}
}

func handleServiceCommand(cmd string, args []string, logger *log.Logger) error {
	cfg, err := buildServiceConfig(cmd, args)
	if err != nil {
		return err
	}

	prg := &program{logger: logger, stopCh: make(chan struct{})}
	if cfg.program != nil {
		prg = cfg.program
	}

	svc, err := service.New(prg, cfg.svc)
	if err != nil {
		return err
	}

	return service.Control(svc, cmd)
}

type serviceConfig struct {
	svc     *service.Config
	program *program
}

func buildServiceConfig(cmd string, args []string) (*serviceConfig, error) {
	svcCfg := &service.Config{
		Name:        serviceName,
		DisplayName: serviceDisplayName,
		Description: serviceDescription,
	}

	if cmd == "install" {
		cfg, err := loadConfig(args)
		if err != nil {
			return nil, err
		}
		svcCfg.Arguments = buildRunArgs(cfg)
		svcCfg.EnvVars = map[string]string{
			"OMNIPULSE_URL": cfg.BaseURL,
			"X_AGENT_TOKEN": cfg.Token,
		}
		return &serviceConfig{
			svc: svcCfg,
			program: &program{
				cfg:    cfg,
				logger: log.New(os.Stdout, "omnipulse-agent: ", log.LstdFlags),
				stopCh: make(chan struct{}),
			},
		}, nil
	}

	return &serviceConfig{svc: svcCfg}, nil
}

func buildRunArgs(cfg Config) []string {
	args := []string{
		"run",
		"--url", cfg.BaseURL,
	}
	if cfg.Interval > 0 {
		args = append(args, "--interval", strconv.Itoa(int(cfg.Interval.Seconds())))
	}
	return args
}

func effectiveTimeout(d time.Duration) time.Duration {
	if d <= 0 {
		return 10 * time.Second
	}
	return d
}

func newBackendHTTPClient(timeout time.Duration) *http.Client {
	timeout = effectiveTimeout(timeout)
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			MaxIdleConnsPerHost:   8,
			IdleConnTimeout:       60 * time.Second,
			TLSHandshakeTimeout:   5 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			ResponseHeaderTimeout: timeout,
		},
	}
}

// drainAndClose drains up to 64 KiB of unread response body so Go's HTTP/1.1
// transport can safely reuse the underlying connection, then closes the body.
func drainAndClose(body io.ReadCloser) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 64*1024))
	_ = body.Close()
}

func runAgent(cfg Config, logger *log.Logger, stopCh <-chan struct{}) {
	logger.Printf("starting omnipulse-agent %s interval=%s url=%s", Version, cfg.Interval, cfg.BaseURL)

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	client := newBackendHTTPClient(cfg.Timeout)
	defer client.CloseIdleConnections()
	defer closeDockerHTTPClient()
	defer closeStorageHTTPClient()
	prevNet := NetTotals{}
	hasPrev := false
	prevIfaces := map[string]gnet.IOCountersStat{}
	hasPrevIfaces := false
	failCount := 0

	// Send facts on startup
	sendFactsToBackend(client, cfg, logger)
	sendServicesToBackend(client, cfg, logger)
	sendProcessesToBackend(client, cfg, logger)
	sendWatchdogToBackend(client, cfg, logger)
	sendLogsToBackend(client, cfg, logger, 5*time.Minute) // initial: look back 5 min
	sendInventoryToBackend(client, cfg, logger)
	sendLogDiscoveryToBackend(client, cfg, logger)

	// Fetch initial monitored log paths
	monitoredLogPaths, _ := fetchMonitoredLogPaths(client, cfg)

	// Track last facts sent time for periodic refresh
	lastFactsSent := time.Now()
	lastLogsSent := time.Now()
	lastInventorySent := time.Now()
	lastDBPolled := time.Now()
	factsInterval := 5 * time.Minute
	logsInterval := 30 * time.Second // logs sent more frequently for live tail
	inventoryInterval := 1 * time.Hour
	dbPollInterval := 1 * time.Minute

	for {
		select {
		case <-sigCtx.Done():
			logger.Println("stopping (signal received)")
			return
		default:
		}
		if stopCh != nil {
			select {
			case <-stopCh:
				logger.Println("stopping")
				return
			default:
			}
		}

		started := time.Now()
		payload, netTotals, netOK, warn := collectMetrics(prevNet, hasPrev)
		if warn != nil {
			logger.Printf("collect warning: %v", warn)
		}

		if err := sendMetrics(client, cfg, payload); err != nil {
			failCount++
			logger.Printf("ingest failed: %v", err)
		} else {
			failCount = 0
			if netOK {
				prevNet = netTotals
				hasPrev = true
			}
		}

		ifaceMetrics, nextIfaces, ifaceOK, ifaceWarn := collectIfaceMetrics(prevIfaces, hasPrevIfaces)
		if ifaceWarn != nil {
			logger.Printf("collect iface warning: %v", ifaceWarn)
		}
		if ifaceOK && len(ifaceMetrics) > 0 {
			if err := sendNetworkMetrics(client, cfg, payload.Timestamp, ifaceMetrics); err != nil {
				logger.Printf("network ingest failed: %v", err)
			}
		}
		if len(nextIfaces) > 0 {
			prevIfaces = nextIfaces
			hasPrevIfaces = true
		}

		// Collect and send network flows (TCP connections with stats)
		sendNetworkFlowsToBackend(client, cfg, logger)

		// Periodically refresh facts (every 5 minutes) — excludes logs
		if time.Since(lastFactsSent) >= factsInterval {
			sendFactsToBackend(client, cfg, logger)
			sendServicesToBackend(client, cfg, logger)
			sendProcessesToBackend(client, cfg, logger)
			sendWatchdogToBackend(client, cfg, logger)
			sendDockerToBackend(client, cfg, logger)
			sendLogDiscoveryToBackend(client, cfg, logger)
			// Refresh monitored paths from backend
			if paths, err := fetchMonitoredLogPaths(client, cfg); err == nil {
				monitoredLogPaths = paths
			}
			lastFactsSent = time.Now()
		}

		// Send logs more frequently (every 30 seconds) for live tail support
		if time.Since(lastLogsSent) >= logsInterval {
			sendLogsToBackend(client, cfg, logger, 1*time.Minute) // 1 min lookback with overlap
			// Also tail monitored log files
			if len(monitoredLogPaths) > 0 {
				sendFileLogsToBackend(client, cfg, logger, monitoredLogPaths, 1*time.Minute)
			}
			sendDockerLogsToBackend(client, cfg, logger, 1*time.Minute)
			lastLogsSent = time.Now()
		}

		// Refresh inventory every 1 hour (packages rarely change)
		if time.Since(lastInventorySent) >= inventoryInterval {
			sendInventoryToBackend(client, cfg, logger)
			lastInventorySent = time.Now()
		}

		// Poll Database & Storage Metrics every minute
		if time.Since(lastDBPolled) >= dbPollInterval {
			pollAllDatabases(client, cfg, logger)
			pollAllStorage(client, cfg, logger)
			lastDBPolled = time.Now()
		}

		sleepFor := nextSleep(cfg.Interval, failCount)
		elapsed := time.Since(started)
		wait := sleepFor - elapsed
		if wait <= 0 {
			continue
		}
		timer := time.NewTimer(wait)
		if stopCh == nil {
			select {
			case <-sigCtx.Done():
				timer.Stop()
				logger.Println("stopping (signal received)")
				return
			case <-timer.C:
			}
			continue
		}

		select {
		case <-sigCtx.Done():
			timer.Stop()
			logger.Println("stopping (signal received)")
			return
		case <-stopCh:
			timer.Stop()
			logger.Println("stopping")
			return
		case <-timer.C:
		}
	}
}

// sendFactsToBackend collects and sends system facts
func sendFactsToBackend(client *http.Client, cfg Config, logger *log.Logger) {
	facts, err := collectFacts()
	if err != nil {
		logger.Printf("facts collect error: %v", err)
		return
	}

	if err := sendFacts(client, cfg, facts); err != nil {
		logger.Printf("facts ingest failed: %v", err)
	} else {
		logger.Printf("facts sent: hostname=%s os=%s cores=%d", facts.Hostname, facts.OSName, facts.CPUCores)
	}
}

// sendServicesToBackend collects and sends discovered services
func sendServicesToBackend(client *http.Client, cfg Config, logger *log.Logger) {
	services, err := collectServices()
	if err != nil {
		logger.Printf("service discovery error: %v", err)
		return
	}

	if err := sendServices(client, cfg, services); err != nil {
		logger.Printf("services ingest failed: %v", err)
	} else {
		logger.Printf("services sent: %d listening services detected", len(services))
	}
}

// sendLogDiscoveryToBackend scans and sends discovered .log files to the backend
func sendLogDiscoveryToBackend(client *http.Client, cfg Config, logger *log.Logger) {
	logFiles := collectLogFiles()
	if err := sendLogDiscovery(client, cfg, logFiles); err != nil {
		logger.Printf("log discovery ingest failed: %v", err)
	} else {
		logger.Printf("log discovery sent: %d .log files found", len(logFiles))
	}
}

// sendFacts sends facts payload to backend
func sendFacts(client *http.Client, cfg Config, facts FactsPayload) error {
	body, err := json.Marshal(facts)
	if err != nil {
		return err
	}

	endpoint := cfg.BaseURL + "/api/ingest/server-facts"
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

func loadConfig(args []string) (Config, error) {
	fs := flag.NewFlagSet("omnipulse-agent", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	flagURL := fs.String("url", "", "Base URL (env OMNIPULSE_URL)")
	flagToken := fs.String("token", "", "Agent token (env X_AGENT_TOKEN or AGENT_TOKEN)")
	flagInterval := fs.Int("interval", 0, "Interval in seconds (env INTERVAL_SECONDS)")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	baseURL := strings.TrimSpace(firstNonEmpty(*flagURL, os.Getenv("OMNIPULSE_URL")))
	token := strings.TrimSpace(firstNonEmpty(*flagToken, os.Getenv("X_AGENT_TOKEN"), os.Getenv("AGENT_TOKEN")))
	if baseURL == "" {
		return Config{}, errors.New("OMNIPULSE_URL is required")
	}
	isDevMode := strings.EqualFold(os.Getenv("OMNIPULSE_ENV"), "dev") ||
		strings.EqualFold(os.Getenv("APP_ENV"), "dev") ||
		strings.EqualFold(os.Getenv("ENV"), "dev")
	if !strings.HasPrefix(strings.ToLower(baseURL), "https://") && !isDevMode {
		return Config{}, errors.New("OMNIPULSE_URL must use https:// outside DEV mode (set OMNIPULSE_ENV=dev for local http)")
	}
	if token == "" {
		return Config{}, errors.New("X_AGENT_TOKEN is required")
	}

	intervalSeconds := 10
	if *flagInterval > 0 {
		intervalSeconds = *flagInterval
	} else if raw := strings.TrimSpace(os.Getenv("INTERVAL_SECONDS")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("invalid INTERVAL_SECONDS: %q", raw)
		}
		intervalSeconds = parsed
	}

	return Config{
		BaseURL:  strings.TrimRight(baseURL, "/"),
		Token:    token,
		Interval: time.Duration(intervalSeconds) * time.Second,
		Timeout:  10 * time.Second,
	}, nil
}

func collectMetrics(prev NetTotals, hasPrev bool) (MetricPayload, NetTotals, bool, error) {
	var warnings []string

	cpuPct, err := readCPU()
	if err != nil {
		warnings = append(warnings, "cpu:"+err.Error())
	}

	memPct, err := readMem()
	if err != nil {
		warnings = append(warnings, "mem:"+err.Error())
	}

	diskPct, err := readDisk()
	if err != nil {
		warnings = append(warnings, "disk:"+err.Error())
	}

	netTotals, netOK, netErr := readNetTotals()
	if netErr != nil {
		warnings = append(warnings, "net:"+netErr.Error())
	}

	netIn := int64(0)
	netOut := int64(0)
	if netOK && hasPrev {
		netIn, netOut = netDelta(prev, netTotals)
	}

	payload := MetricPayload{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		CPU:       cpuPct,
		Mem:       memPct,
		Disk:      diskPct,
		NetIn:     netIn,
		NetOut:    netOut,
	}

	if len(warnings) > 0 {
		return payload, netTotals, netOK, errors.New(strings.Join(warnings, "; "))
	}
	return payload, netTotals, netOK, nil
}

func sendMetrics(client *http.Client, cfg Config, payload MetricPayload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	endpoint := cfg.BaseURL + "/api/ingest/server-metrics"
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

func sendNetworkMetrics(client *http.Client, cfg Config, timestamp string, ifaces []NetIfaceMetric) error {
	if len(ifaces) == 0 {
		return nil
	}

	payload := NetIfacePayload{
		Timestamp:  timestamp,
		Interfaces: ifaces,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	endpoint := cfg.BaseURL + "/api/ingest/server-network"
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

func readCPU() (float64, error) {
	values, err := cpu.Percent(0, false)
	if err != nil {
		return 0, err
	}
	if len(values) == 0 {
		return 0, errors.New("cpu percent empty")
	}
	return values[0], nil
}

func readMem() (float64, error) {
	stats, err := mem.VirtualMemory()
	if err != nil {
		return 0, err
	}
	return stats.UsedPercent, nil
}

func readDisk() (float64, error) {
	stats, err := disk.Usage("/")
	if err != nil {
		return 0, err
	}
	return stats.UsedPercent, nil
}

func readNetTotals() (NetTotals, bool, error) {
	stats, err := gnet.IOCounters(true)
	if err != nil {
		return NetTotals{}, false, err
	}
	total := NetTotals{}
	for _, stat := range stats {
		if isLoopback(stat.Name) {
			continue
		}
		total.In += stat.BytesRecv
		total.Out += stat.BytesSent
	}
	return total, true, nil
}

func collectIfaceMetrics(prev map[string]gnet.IOCountersStat, hasPrev bool) ([]NetIfaceMetric, map[string]gnet.IOCountersStat, bool, error) {
	stats, err := gnet.IOCounters(true)
	if err != nil {
		return nil, prev, false, err
	}

	next := make(map[string]gnet.IOCountersStat, len(stats))
	for _, stat := range stats {
		if isLoopback(stat.Name) {
			continue
		}
		next[stat.Name] = stat
	}

	if !hasPrev {
		return nil, next, false, nil
	}

	metrics := make([]NetIfaceMetric, 0, len(next))
	for name, curr := range next {
		old, ok := prev[name]
		if !ok {
			continue
		}
		bytesIn, ok1 := safeDelta(old.BytesRecv, curr.BytesRecv)
		bytesOut, ok2 := safeDelta(old.BytesSent, curr.BytesSent)
		packetsIn, ok3 := safeDelta(old.PacketsRecv, curr.PacketsRecv)
		packetsOut, ok4 := safeDelta(old.PacketsSent, curr.PacketsSent)
		errorsIn, ok5 := safeDelta(old.Errin, curr.Errin)
		errorsOut, ok6 := safeDelta(old.Errout, curr.Errout)
		if !(ok1 && ok2 && ok3 && ok4 && ok5 && ok6) {
			continue
		}
		metrics = append(metrics, NetIfaceMetric{
			Iface:      name,
			BytesIn:    bytesIn,
			BytesOut:   bytesOut,
			PacketsIn:  packetsIn,
			PacketsOut: packetsOut,
			ErrorsIn:   errorsIn,
			ErrorsOut:  errorsOut,
		})
	}

	return metrics, next, len(metrics) > 0, nil
}

func safeDelta(prev, curr uint64) (int64, bool) {
	if curr < prev {
		return 0, false
	}
	return int64(curr - prev), true
}

func isLoopback(name string) bool {
	normalized := strings.ToLower(name)
	return strings.HasPrefix(normalized, "lo")
}

func netDelta(prev, curr NetTotals) (int64, int64) {
	if curr.In < prev.In || curr.Out < prev.Out {
		return 0, 0
	}
	return int64(curr.In - prev.In), int64(curr.Out - prev.Out)
}

func nextSleep(interval time.Duration, failCount int) time.Duration {
	if failCount <= 0 {
		return interval
	}
	backoff := interval * time.Duration(1<<minInt(failCount, 4))
	if backoff > 60*time.Second {
		backoff = 60 * time.Second
	}
	if backoff < interval {
		backoff = interval
	}
	return backoff
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
