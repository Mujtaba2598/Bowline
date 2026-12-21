# Installing Bowline

## Requirements

| Component | Requirement |
|---|---|
| Control plane, agent, CLI | Go 1.24+ to build (tested with Go 1.27.5); no runtime dependencies for `process` workloads |
| Dashboard (optional) | Node.js 20+ and npm to build; only static files are needed at runtime |
| Docker runtime (optional) | A reachable Docker daemon and CLI on the agent host |
| Certificates (optional) | `openssl` for `scripts/gen-certs.sh` |

## From source

```bash
git clone https://github.com/Mujtaba2598/Bowline.git
cd Bowline
make build          # builds bin/bowline-apiserver, bin/bowline-agent, bin/bowlinectl and web/dist
```

If npm is unavailable, build only Go pieces with `go build -o bin/ ./cmd/...`; the API and CLI work without the dashboard.

Install to a system location:

```bash
sudo install -m 0755 bin/bowline-apiserver bin/bowline-agent bin/bowlinectl /usr/local/bin/
```

## Prebuilt binaries

Release archives (when published) contain `bowline-apiserver`, `bowline-agent`, `bowlinectl` and `web.tar.gz` for Linux amd64/arm64, macOS, and Windows (CLI/agent/control plane). Extract, place binaries in `PATH`, and unpack `web.tar.gz` to a directory passed via `--web-dir`.

## First run

```bash
bowline-apiserver --data-dir /var/lib/bowline --listen :8080 --web-dir /usr/share/bowline/web
```

If you do not pass `--admin-password`, read the generated password:

```bash
cat /var/lib/bowline/admin-password
```

The join token is in `/var/lib/bowline/join-token`. Start an agent:

```bash
bowline-agent --server http://127.0.0.1:8080 --token "$(cat /var/lib/bowline/join-token)" --name node-1
```

Log in with the CLI:

```bash
bowlinectl --server http://127.0.0.1:8080 login --username admin --password '<password>'
bowlinectl get nodes
```

## Docker

```bash
docker build -f deploy/Dockerfile -t bowline:0.1.0 .
docker run -d --name bowline -p 8080:8080 -v bowline-data:/data bowline:0.1.0
```

Or with compose: `docker compose -f deploy/docker-compose.yml up -d`.

The agent is normally run directly on each node (it needs access to the host's processes or Docker socket), not in the control-plane container.

## systemd

Use `deploy/systemd/bowline-apiserver.service` and `deploy/systemd/bowline-agent.service`. See [DEPLOYMENT.md](DEPLOYMENT.md).

## Verifying the installation

```bash
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/api/v1/version
bowlinectl health
bowlinectl diagnostics
```

`bowlinectl diagnostics` reports each subsystem with a status and a remediation hint when something is wrong.
