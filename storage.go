package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type StorageConfigItem struct {
	ID               int    `json:"id"`
	PublicID         string `json:"public_id"`
	Name             string `json:"name"`
	Provider         string `json:"provider"`
	EndpointURL      string `json:"endpoint_url"`
	S3EndpointURL    string `json:"s3_endpoint_url"`
	FilerEndpointURL string `json:"filer_endpoint_url"`
}

type StorageConfigRes struct {
	Instances []StorageConfigItem `json:"instances"`
}

type StorageMetricIngestReq struct {
	Timestamp         string         `json:"timestamp"`
	StorageInstanceID int            `json:"storage_instance_id"`
	IsHealthy         bool           `json:"is_healthy"`
	IsQuorumOK        bool           `json:"is_quorum_ok"`
	MasterLeader      string         `json:"master_leader"`
	VolumeCount       int            `json:"volume_count"`
	ActiveVolumes     int            `json:"active_volumes"`
	ReadOnlyVolumes   int            `json:"read_only_volumes"`
	TotalBytes        int64          `json:"total_bytes"`
	UsedBytes         int64          `json:"used_bytes"`
	FreeBytes         int64          `json:"free_bytes"`
	FileCount         int64          `json:"file_count"`
	S3Healthy         bool           `json:"s3_healthy"`
	FilerHealthy      bool           `json:"filer_healthy"`
	LatencyMs         float64        `json:"latency_ms"`
	ErrorMessage      string         `json:"error_message"`
	AdditionalMetrics map[string]any `json:"additional_metrics,omitempty"`
}

var (
	storagePollRunning atomic.Bool
	storageClientMu    sync.Mutex
	storageHTTPClient  *http.Client
)

const maxConcurrentStoragePolls = 4

func getStorageHTTPClient() *http.Client {
	storageClientMu.Lock()
	defer storageClientMu.Unlock()
	if storageHTTPClient != nil {
		return storageHTTPClient
	}
	storageHTTPClient = &http.Client{
		Timeout: 6 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   3 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			MaxIdleConns:          8,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       30 * time.Second,
			TLSHandshakeTimeout:   4 * time.Second,
			ResponseHeaderTimeout: 6 * time.Second,
		},
	}
	return storageHTTPClient
}

func closeStorageHTTPClient() {
	storageClientMu.Lock()
	defer storageClientMu.Unlock()
	if storageHTTPClient != nil {
		storageHTTPClient.CloseIdleConnections()
		storageHTTPClient = nil
	}
}

func fetchStorageConfigs(client *http.Client, cfg Config) ([]StorageConfigItem, error) {
	endpoint := cfg.BaseURL + "/api/ingest/storage-instances/config"
	ctx, cancel := context.WithTimeout(context.Background(), effectiveTimeout(cfg.Timeout))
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

	var res StorageConfigRes
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	return res.Instances, nil
}

func pollAllStorage(client *http.Client, cfg Config, logger *log.Logger) {
	if !storagePollRunning.CompareAndSwap(false, true) {
		logger.Printf("storage poll skipped: previous cycle still running")
		return
	}
	defer storagePollRunning.Store(false)

	configs, err := fetchStorageConfigs(client, cfg)
	if err != nil || len(configs) == 0 {
		if err != nil {
			logger.Printf("storage-config fetch failed: %v", err)
		}
		return
	}

	sem := make(chan struct{}, maxConcurrentStoragePolls)
	var wg sync.WaitGroup
	for _, st := range configs {
		wg.Add(1)
		sem <- struct{}{}
		go func(item StorageConfigItem) {
			defer wg.Done()
			defer func() { <-sem }()
			pollSeaweedFSInstance(client, cfg, logger, item)
		}(st)
	}
	wg.Wait()
}

func pollSeaweedFSInstance(client *http.Client, cfg Config, logger *log.Logger, st StorageConfigItem) {
	localClient := getStorageHTTPClient()
	metric := collectSeaweedFSMetrics(localClient, st)

	body, err := json.Marshal(metric)
	if err != nil {
		return
	}
	endpoint := cfg.BaseURL + "/api/ingest/storage-metrics"
	ctx, cancel := context.WithTimeout(context.Background(), effectiveTimeout(cfg.Timeout))
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Agent-Token", cfg.Token)

	resp, err := client.Do(httpReq)
	if err != nil {
		logger.Printf("storage metrics ingest failed [%s]: %v", st.Name, err)
		return
	}
	defer drainAndClose(resp.Body)
}

func collectSeaweedFSMetrics(localClient *http.Client, st StorageConfigItem) StorageMetricIngestReq {
	start := time.Now()
	metric := StorageMetricIngestReq{
		Timestamp:         time.Now().UTC().Format(time.RFC3339Nano),
		StorageInstanceID: st.ID,
		IsQuorumOK:        true,
	}

	masterURL := strings.TrimRight(st.EndpointURL, "/")
	if masterURL == "" {
		metric.ErrorMessage = "empty master endpoint_url"
		return metric
	}

	resp, err := localClient.Get(masterURL + "/dir/status")
	metric.LatencyMs = float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		metric.ErrorMessage = err.Error()
		return metric
	}
	defer drainAndClose(resp.Body)

	if resp.StatusCode >= 400 {
		metric.ErrorMessage = fmt.Sprintf("master HTTP %d", resp.StatusCode)
		return metric
	}

	var dirStatus struct {
		Topology struct {
			Max         int `json:"Max"`
			Free        int `json:"Free"`
			DataCenters []struct {
				ID    string `json:"Id"`
				Racks []struct {
					DataNodes []struct {
						URL       string `json:"Url"`
						Volumes   int    `json:"Volumes"`
						Max       int    `json:"Max"`
						FileCount int64  `json:"FileCount"`
					} `json:"DataNodes"`
				} `json:"Racks"`
			} `json:"DataCenters"`
		} `json:"Topology"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&dirStatus); err != nil {
		metric.ErrorMessage = fmt.Sprintf("decode dir/status: %v", err)
		return metric
	}

	metric.IsHealthy = true
	var dataNodeURLs []string
	for _, dc := range dirStatus.Topology.DataCenters {
		for _, rack := range dc.Racks {
			for _, dn := range rack.DataNodes {
				metric.VolumeCount += dn.Volumes
				metric.ActiveVolumes += dn.Volumes
				metric.FileCount += dn.FileCount
				if dn.URL != "" {
					dataNodeURLs = append(dataNodeURLs, dn.URL)
				}
			}
		}
	}

	// Check cluster status for leader & quorum
	if cResp, err := localClient.Get(masterURL + "/cluster/status"); err == nil {
		var cStatus struct {
			IsLeader bool   `json:"IsLeader"`
			Leader   string `json:"Leader"`
			Peers    []any  `json:"Peers"`
		}
		if err := json.NewDecoder(cResp.Body).Decode(&cStatus); err == nil {
			metric.MasterLeader = cStatus.Leader
			metric.IsQuorumOK = cStatus.Leader != ""
		}
		drainAndClose(cResp.Body)
	}

	// Query volume server /status for disk usage & volume/file details if reachable
	var volFileCount int64
	var readOnlyCount int
	for _, dnURL := range dataNodeURLs {
		target := dnURL
		if !strings.HasPrefix(target, "http") {
			target = "http://" + target
		}
		if vResp, err := localClient.Get(strings.TrimRight(target, "/") + "/status"); err == nil {
			var vStatus struct {
				DiskStatuses []struct {
					All  int64 `json:"all"`
					Used int64 `json:"used"`
					Free int64 `json:"free"`
				} `json:"DiskStatuses"`
				Volumes []struct {
					FileCount int64 `json:"FileCount"`
					ReadOnly  bool  `json:"ReadOnly"`
				} `json:"Volumes"`
			}
			if err := json.NewDecoder(vResp.Body).Decode(&vStatus); err == nil {
				for _, d := range vStatus.DiskStatuses {
					metric.TotalBytes += d.All
					metric.UsedBytes += d.Used
					metric.FreeBytes += d.Free
				}
				for _, v := range vStatus.Volumes {
					volFileCount += v.FileCount
					if v.ReadOnly {
						readOnlyCount++
					}
				}
			}
			drainAndClose(vResp.Body)
		}
	}
	if metric.FileCount == 0 && volFileCount > 0 {
		metric.FileCount = volFileCount
	}
	metric.ReadOnlyVolumes = readOnlyCount
	if metric.VolumeCount >= readOnlyCount {
		metric.ActiveVolumes = metric.VolumeCount - readOnlyCount
	}

	if st.S3EndpointURL != "" {
		if s3Resp, err := localClient.Get(strings.TrimRight(st.S3EndpointURL, "/")); err == nil {
			drainAndClose(s3Resp.Body)
			metric.S3Healthy = s3Resp.StatusCode < 500
		}
	}
	if st.FilerEndpointURL != "" {
		if fResp, err := localClient.Get(strings.TrimRight(st.FilerEndpointURL, "/")); err == nil {
			drainAndClose(fResp.Body)
			metric.FilerHealthy = fResp.StatusCode < 500
		}
	}

	return metric
}
