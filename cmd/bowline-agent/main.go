// Command bowline-agent runs a Bowline node agent. The agent registers the
// node, reports real host usage, executes assigned allocations through the
// configured runtimes and ships logs and status back to the control plane.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Mujtaba2598/Bowline/internal/agent"
	"github.com/Mujtaba2598/Bowline/pkg/version"
)

type labelFlags []string

func (l *labelFlags) String() string { return strings.Join(*l, ",") }
func (l *labelFlags) Set(v string) error {
	*l = append(*l, v)
	return nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	var (
		server   = flag.String("server", envOr("BOWLINE_SERVER", "http://127.0.0.1:8080"), "control plane URL")
		token    = flag.String("token", envOr("BOWLINE_JOIN_TOKEN", ""), "join token for first registration")
		name     = flag.String("name", envOr("BOWLINE_NODE_NAME", ""), "node name (default: hostname)")
		cluster  = flag.String("cluster", envOr("BOWLINE_CLUSTER", "local"), "cluster name")
		dataDir  = flag.String("data-dir", envOr("BOWLINE_AGENT_DATA_DIR", "./.bowline-agent"), "directory for workload logs, state and credentials")
		runtimes = flag.String("runtimes", envOr("BOWLINE_RUNTIMES", "process,docker"), "comma-separated runtimes to expose (process, docker)")
		cacert   = flag.String("cacert", envOr("BOWLINE_CA_CERT", ""), "CA certificate to verify the server (PEM)")
		cert     = flag.String("cert", envOr("BOWLINE_CLIENT_CERT", ""), "client certificate for mutual TLS (PEM)")
		key      = flag.String("key", envOr("BOWLINE_CLIENT_KEY", ""), "client key for mutual TLS (PEM)")
		insecure = flag.Bool("insecure-skip-verify", false, "skip TLS certificate verification (testing only)")
		interval = flag.Duration("heartbeat-interval", 2*time.Second, "heartbeat interval")
		labels   labelFlags
		versionF = flag.Bool("version", false, "print version and exit")
	)
	flag.Var(&labels, "label", "node label key=value (repeatable)")
	flag.Parse()
	if *versionF {
		fmt.Println(version.Get())
		return
	}
	nodeName := *name
	if nodeName == "" {
		h, err := os.Hostname()
		if err != nil || h == "" {
			nodeName = "node-" + fmt.Sprint(os.Getpid())
		} else {
			nodeName = h
		}
	}
	labelMap := map[string]string{}
	for _, l := range labels {
		k, v, ok := strings.Cut(l, "=")
		if !ok || strings.TrimSpace(k) == "" {
			fmt.Fprintf(os.Stderr, "invalid label %q: expected key=value\n", l)
			os.Exit(2)
		}
		labelMap[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	rtList := []string{}
	for _, r := range strings.Split(*runtimes, ",") {
		if r = strings.TrimSpace(r); r != "" {
			rtList = append(rtList, r)
		}
	}

	hc := &http.Client{Timeout: 15 * time.Second}
	if strings.HasPrefix(*server, "https://") {
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: *insecure}
		if *cacert != "" {
			pem, err := os.ReadFile(*cacert)
			if err != nil {
				fmt.Fprintf(os.Stderr, "read CA certificate: %v\n", err)
				os.Exit(1)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				fmt.Fprintln(os.Stderr, "CA certificate file contains no valid certificates")
				os.Exit(1)
			}
			tlsCfg.RootCAs = pool
		}
		if *cert != "" || *key != "" {
			if *cert == "" || *key == "" {
				fmt.Fprintln(os.Stderr, "both --cert and --key are required for mutual TLS")
				os.Exit(1)
			}
			pair, err := tls.LoadX509KeyPair(*cert, *key)
			if err != nil {
				fmt.Fprintf(os.Stderr, "load client certificate: %v\n", err)
				os.Exit(1)
			}
			tlsCfg.Certificates = []tls.Certificate{pair}
		}
		hc.Transport = &http.Transport{TLSClientConfig: tlsCfg, Proxy: http.ProxyFromEnvironment}
		if *insecure {
			slog.Warn("TLS certificate verification is disabled; do not use this in production")
		}
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})).With("component", "agent", "node", nodeName)
	slog.SetDefault(logger)

	a, err := agent.New(agent.Config{
		Server: *server, JoinToken: *token, Name: nodeName, Cluster: *cluster, Labels: labelMap,
		DataDir: *dataDir, Runtimes: rtList, HeartbeatInterval: *interval, HTTPClient: hc, Logger: logger,
	})
	if err != nil {
		logger.Error("failed to initialize agent", "error", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		s := <-sig
		logger.Info("shutdown signal received; leaving workloads running for adoption", "signal", s.String())
		cancel()
	}()
	logger.Info("starting bowline agent", "version", version.Version, "server", *server, "runtimes", strings.Join(rtList, ","), "dataDir", *dataDir)
	if err := a.Run(ctx); err != nil {
		if ctx.Err() != nil {
			return
		}
		logger.Error("agent stopped with an error", "error", err)
		os.Exit(1)
	}
}
