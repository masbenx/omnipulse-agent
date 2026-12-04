## [v1.2.171] - 2026-12-04
### Changed
- Automated release via script.

## [Unreleased] - 2026-12-03
### Fixed
- Fix Unix socket File Descriptor (FD) leak to `/var/run/docker.sock` by reusing a shared, bounded `http.Client`/`http.Transport` with `IdleConnTimeout` instead of creating a new transport per polling cycle (`docker.go`).
- Accept `2xx` (including `202 Accepted`) and apply staged cooldown backoff (`1m -> 5m -> 15m`) on `404`/`405` for `/api/ingest/network-flows` to prevent log spam against older backends (`network.go`).
- Drain and close all HTTP response bodies (`drainAndClose`) across ingest senders so HTTP keep-alive connections are reused cleanly.
- Add `exec.CommandContext` timeouts for `ss`, `journalctl`, and `tail`, filter `omnipulse-watcher` self-logs, cap log discovery entries, bound concurrent DBM/Storage polling with overlap guards, and handle `SIGINT`/`SIGTERM` graceful shutdown (`main.go`, `logs.go`, `dbm.go`, `storage.go`, `discovery.go`, `processes.go`, `watchdog.go`).

## [v1.2.170] - 2026-11-17
### Changed
- Automated release via script.

## [v1.2.169] - 2026-11-16
### Added
- Add native RESP TCP Redis polling (`connected_clients`, `used_memory`, `keyspace_hits/misses`, `evicted_keys`, `SLOWLOG GET`) in `dbm.go`.
- Add SeaweedFS / Object Storage local polling (`storage.go`) via `/api/ingest/storage-instances/config` and `/api/ingest/storage-metrics`.
- Add Docker container stats & multiplexed container log tailing (`docker.go`) via `/var/run/docker.sock`.

## [v1.2.168] - 2026-11-15
### Changed
- Automated release via script.

## [v1.2.167] - 2026-11-15
### Changed
- Automated release via script.

## [v1.2.165] - 2026-03-03
### Changed
- Automated release via script.

## [v1.2.164] - 2026-02-27
### Changed
- Manual update for perhutani-dev-01 deployment.

## [v1.2.163] - 2026-02-27
### Changed
- Automated release via script.

## [v1.2.162] - 2026-02-26
### Changed
- Automated release via script.

## [v1.2.161] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.160] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.159] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.158] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.157] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.156] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.155] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.154] - 2026-02-18
### Added
- **Service Auto-Detection (M43-02)**: Scan listening ports via `gopsutil net.Connections`, 30+ well-known port mappings, process name resolution via `/proc/<pid>/comm`, send to `POST /api/ingest/server-services` on startup + every 5 min, discovery info in test command output

## [v1.2.153] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.152] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.151] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.150] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.149] - 2026-02-18
### Changed
- Automated release via script.

## [v1.2.148] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.147] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.146] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.145] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.144] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.143] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.142] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.141] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.140] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.139] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.138] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.137] - 2026-02-17
### Changed
- Automated release via script.

## [v1.2.136] - 2026-02-16
### Changed
- Automated release via script.

## [v1.2.135] - 2026-02-16
### Changed
- Automated release via script.

## [v1.2.134] - 2026-02-16
### Changed
- Automated release via script.

## [v1.2.133] - 2026-02-16
### Changed
- Automated release via script.

## [v1.2.132] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.131] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.130] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.129] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.128] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.127] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.126] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.125] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.124] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.123] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.122] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.121] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.120] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.119] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.118] - 2026-02-14
### Changed
- Automated release via script.

## [v1.2.117] - 2026-02-12
### Changed
- Automated release via script.

## [v1.2.116] - 2026-02-12
### Changed
- Automated release via script.

## [v1.2.115] - 2026-02-12
### Changed
- Automated release via script.

## [v1.2.114] - 2026-02-12
### Changed
- Automated release via script.

## [v1.2.113] - 2026-02-12
### Changed
- Automated release via script.

## [v1.2.112] - 2026-02-12
### Changed
- Automated release via script.

## [v1.2.111] - 2026-02-12
### Changed
- Automated release via script.

## [v1.2.110] - 2026-02-12
### Changed
- Automated release via script.

## [v1.2.109] - 2026-02-11
### Changed
- Automated release via script.

## [v1.2.108] - 2026-02-11
### Changed
- Automated release via script.

## [v1.2.107] - 2026-02-11
### Changed
- Automated release via script.

## [v1.2.106] - 2026-02-11
### Changed
- Automated release via script.

## [v1.2.105] - 2026-02-11
### Changed
- Automated release via script.

## [v1.2.104] - 2026-02-11
### Changed
- Automated release via script.

## [v1.2.103] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.102] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.101] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.100] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.99] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.98] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.97] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.96] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.95] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.94] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.93] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.92] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.91] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.90] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.89] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.88] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.87] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.86] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.85] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.84] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.83] - 2026-02-10
### Changed
- Automated release via script.

## [v1.2.82] - 2026-02-09
### Changed
- Automated release via script.

## [v1.2.81] - 2026-02-09
### Changed
- Automated release via script.

## [v1.2.80] - 2026-02-09
### Changed
- Automated release via script.

## [v1.2.79] - 2026-02-09
### Changed
- Automated release via script.

## [v1.2.78] - 2026-02-09
### Changed
- Automated release via script.

## [v1.2.77] - 2026-02-09
### Changed
- Automated release via script.

## [v1.2.76] - 2026-02-09
### Changed
- Automated release via script.

# Changelog

## [v1.2.2] - 2024-01-29
### Changed
- Standardized release workflow with GitHub Actions (`release.yml`).
- Added agent prompt context (`.github/prompts/omnipulse.prompt.md`).
