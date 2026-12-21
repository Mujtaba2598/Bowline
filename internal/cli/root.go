// Package cli implements bowlinectl, the Bowline command line client.
package cli

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/pkg/sdk"
	"github.com/Mujtaba2598/Bowline/pkg/version"
)

// App holds CLI state shared by commands.
type App struct {
	Server     string
	Token      string
	Username   string
	Password   string
	ConfigPath string
	Output     string
	CACert     string
	Insecure   bool
	Out        io.Writer
	Err        io.Writer

	client *sdk.Client
}

type savedConfig struct {
	Server string `json:"server"`
	Token  string `json:"token"`
}

func defaultConfigPath() string {
	if p := os.Getenv("BOWLINE_CONFIG"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".bowlinectl.json"
	}
	return filepath.Join(home, ".bowline", "config.json")
}

func (a *App) loadConfig() savedConfig {
	var c savedConfig
	b, err := os.ReadFile(a.ConfigPath)
	if err != nil {
		return c
	}
	_ = json.Unmarshal(b, &c)
	return c
}

func (a *App) saveConfig(c savedConfig) error {
	if err := os.MkdirAll(filepath.Dir(a.ConfigPath), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a.ConfigPath, b, 0o600)
}

func (a *App) httpClient() (*http.Client, error) {
	hc := &http.Client{Timeout: 30 * time.Second}
	if strings.HasPrefix(a.Server, "https://") {
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: a.Insecure}
		if a.CACert != "" {
			pem, err := os.ReadFile(a.CACert)
			if err != nil {
				return nil, fmt.Errorf("read CA certificate: %w", err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, errors.New("CA certificate file contains no valid certificates")
			}
			tlsCfg.RootCAs = pool
		}
		hc.Transport = &http.Transport{TLSClientConfig: tlsCfg, Proxy: http.ProxyFromEnvironment}
	}
	return hc, nil
}

// Client returns an authenticated API client.
func (a *App) Client() (*sdk.Client, error) {
	if a.client != nil {
		return a.client, nil
	}
	hc, err := a.httpClient()
	if err != nil {
		return nil, err
	}
	cl, err := sdk.New(sdk.Config{Server: a.Server, Token: a.Token, HTTPClient: hc})
	if err != nil {
		return nil, err
	}
	if cl.Token() == "" {
		if a.Username == "" || a.Password == "" {
			return nil, errors.New("not authenticated: run 'bowlinectl login', set BOWLINE_TOKEN or pass --username and --password")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := cl.Login(ctx, a.Username, a.Password); err != nil {
			return nil, err
		}
	}
	a.client = cl
	return cl, nil
}

// NewRootCmd builds the bowlinectl command tree.
func NewRootCmd() *cobra.Command {
	a := &App{Out: os.Stdout, Err: os.Stderr}
	root := &cobra.Command{
		Use:           "bowlinectl",
		Short:         "Command line client for the Bowline intelligent infrastructure orchestration platform",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version.Version,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if a.ConfigPath == "" {
				a.ConfigPath = defaultConfigPath()
			}
			cfg := a.loadConfig()
			if a.Server == "" {
				a.Server = cfg.Server
			}
			if a.Server == "" {
				a.Server = os.Getenv("BOWLINE_SERVER")
			}
			if a.Server == "" {
				a.Server = "http://127.0.0.1:8080"
			}
			if a.Token == "" {
				a.Token = cfg.Token
			}
			if a.Token == "" {
				a.Token = os.Getenv("BOWLINE_TOKEN")
			}
			if a.Username == "" {
				a.Username = os.Getenv("BOWLINE_USERNAME")
			}
			if a.Password == "" {
				a.Password = os.Getenv("BOWLINE_PASSWORD")
			}
			return nil
		},
	}
	root.SetOut(a.Out)
	root.SetErr(a.Err)
	pf := root.PersistentFlags()
	pf.StringVar(&a.Server, "server", "", "API server URL (env BOWLINE_SERVER, default http://127.0.0.1:8080)")
	pf.StringVar(&a.Token, "token", "", "bearer token (env BOWLINE_TOKEN)")
	pf.StringVar(&a.Username, "username", "", "username for direct login (env BOWLINE_USERNAME)")
	pf.StringVar(&a.Password, "password", "", "password for direct login (env BOWLINE_PASSWORD)")
	pf.StringVarP(&a.Output, "output", "o", "table", "output format: table, json or yaml")
	pf.StringVar(&a.CACert, "cacert", "", "CA certificate for TLS verification")
	pf.BoolVar(&a.Insecure, "insecure-skip-verify", false, "skip TLS certificate verification (testing only)")
	pf.StringVar(&a.ConfigPath, "config", "", "config file path (default ~/.bowline/config.json)")
	pf.String("kubeconfig", "", "ignored; present for muscle memory")

	root.AddCommand(
		a.loginCmd(), a.logoutCmd(), a.whoamiCmd(), a.versionCmd(),
		a.getCmd(), a.describeCmd(), a.applyCmd(), a.runCmd(), a.deleteCmd(), a.scaleCmd(), a.logsCmd(),
		a.cordonCmd(), a.uncordonCmd(), a.approveCmd(), a.rejectCmd(), a.diagnoseCmd(), a.explainCmd(),
		a.simulateCmd(), a.riskCmd(), a.forecastCmd(), a.anomaliesCmd(), a.fragmentationCmd(), a.twinCmd(),
		a.joinTokenCmd(), a.rotateTokenCmd(), a.healthCmd(), a.diagnosticsCmd(), a.metricsCmd(), a.backupCmd(),
		a.accessCmd(), a.automationCmd(),
	)
	return root
}

// Execute runs the CLI.
func Execute() int {
	if err := NewRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

// --- output helpers ---

func (a *App) print(v any, table func(w io.Writer)) {
	switch strings.ToLower(a.Output) {
	case "json":
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(a.Out, string(b))
	case "yaml":
		b, _ := yaml.Marshal(v)
		fmt.Fprint(a.Out, string(b))
	default:
		if table != nil {
			table(a.Out)
			return
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(a.Out, string(b))
	}
}

func newTab(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
}

func age(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func ts(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func fmtMiB(b int64) string {
	return fmt.Sprintf("%.1fMi", float64(b)/(1<<20))
}

// --- session commands ---

func (a *App) loginCmd() *cobra.Command {
	var username, password string
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in and save the session token to the config file",
		RunE: func(cmd *cobra.Command, args []string) error {
			if username == "" {
				username = a.Username
			}
			if username == "" {
				username = "admin"
			}
			if password == "" {
				password = a.Password
				if password == "" {
					password = os.Getenv("BOWLINE_ADMIN_PASSWORD")
				}
			}
			if password == "" {
				return errors.New("password is required: pass --password or set BOWLINE_PASSWORD")
			}
			hc, err := a.httpClient()
			if err != nil {
				return err
			}
			cl, err := sdk.New(sdk.Config{Server: a.Server, HTTPClient: hc})
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			resp, err := cl.Login(ctx, username, password)
			if err != nil {
				return err
			}
			if err := a.saveConfig(savedConfig{Server: a.Server, Token: resp.Token}); err != nil {
				return fmt.Errorf("login succeeded but saving config failed: %w", err)
			}
			fmt.Fprintf(a.Out, "Logged in as %s at %s (token expires %s)\nConfig saved to %s\n", resp.User.Name, a.Server, ts(resp.ExpiresAt), a.ConfigPath)
			return nil
		},
	}
	cmd.Flags().StringVar(&username, "username", "", "username (default admin)")
	cmd.Flags().StringVar(&password, "password", "", "password")
	return cmd
}

func (a *App) logoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove the saved session token",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := a.loadConfig()
			cfg.Token = ""
			if err := a.saveConfig(cfg); err != nil {
				return err
			}
			fmt.Fprintln(a.Out, "Logged out")
			return nil
		},
	}
}

func (a *App) whoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show the current user and permissions",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			me, err := cl.Me(cmd.Context())
			if err != nil {
				return err
			}
			if strings.EqualFold(a.Output, "json") || strings.EqualFold(a.Output, "yaml") {
				a.print(me, nil)
				return nil
			}
			fmt.Fprintf(a.Out, "User: %s (%s)\nRoles: %s\nServer: %s\n", me.User.Name, me.User.DisplayName, strings.Join(me.User.Roles, ", "), a.Server)
			return nil
		},
	}
}

func (a *App) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the client version and the server version",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintf(a.Out, "bowlinectl %s\n", version.Version)
			hc, err := a.httpClient()
			if err != nil {
				return nil
			}
			cl, err := sdk.New(sdk.Config{Server: a.Server, HTTPClient: hc})
			if err != nil {
				return nil
			}
			v, err := cl.Version(cmd.Context())
			if err != nil {
				fmt.Fprintf(a.Out, "server %s: unreachable (%v)\n", a.Server, err)
				return nil
			}
			b, _ := json.Marshal(v)
			fmt.Fprintf(a.Out, "server %s: %s\n", a.Server, string(b))
			return nil
		},
	}
}

func (a *App) healthCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "health",
		Short: "Show detailed server health checks",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			h, err := cl.SystemHealth(cmd.Context())
			if err != nil {
				return err
			}
			if strings.EqualFold(a.Output, "json") || strings.EqualFold(a.Output, "yaml") {
				a.print(h, nil)
				return nil
			}
			var out struct {
				Status string `json:"status"`
				Checks []struct {
					Name    string `json:"name"`
					Status  string `json:"status"`
					Message string `json:"message"`
				} `json:"checks"`
			}
			_ = remarshal(h, &out)
			fmt.Fprintf(a.Out, "Overall: %s\n\n", out.Status)
			tw := newTab(a.Out)
			fmt.Fprintln(tw, "CHECK\tSTATUS\tMESSAGE")
			for _, c := range out.Checks {
				fmt.Fprintf(tw, "%s\t%s\t%s\n", c.Name, c.Status, c.Message)
			}
			return tw.Flush()
		},
	}
}

func (a *App) diagnosticsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "diagnostics",
		Short: "Run server self-diagnostics and list checks that need attention",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			d, err := cl.SystemDiagnostics(cmd.Context())
			if err != nil {
				return err
			}
			if strings.EqualFold(a.Output, "json") || strings.EqualFold(a.Output, "yaml") {
				a.print(d, nil)
				return nil
			}
			var out struct {
				Overall string `json:"overall"`
				Summary struct {
					OK   int `json:"ok"`
					Info int `json:"info"`
					Warn int `json:"warn"`
					Fail int `json:"fail"`
				} `json:"summary"`
				Checks []struct {
					Category string `json:"category"`
					Status   string `json:"status"`
					Title    string `json:"title"`
					Detail   string `json:"detail"`
					Remedy   string `json:"remedy"`
				} `json:"checks"`
			}
			_ = remarshal(d, &out)
			fmt.Fprintf(a.Out, "Overall: %s (ok=%d info=%d warn=%d fail=%d)\n\n", out.Overall, out.Summary.OK, out.Summary.Info, out.Summary.Warn, out.Summary.Fail)
			tw := newTab(a.Out)
			fmt.Fprintln(tw, "STATUS\tCATEGORY\tCHECK\tDETAIL\tREMEDY")
			for _, c := range out.Checks {
				if c.Status == "ok" && a.Output != "all" {
					continue
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", c.Status, c.Category, c.Title, c.Detail, c.Remedy)
			}
			return tw.Flush()
		},
	}
}

func (a *App) metricsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "metrics",
		Short: "Show live cluster metrics",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			m, err := cl.ClusterMetrics(cmd.Context())
			if err != nil {
				return err
			}
			if strings.EqualFold(a.Output, "json") || strings.EqualFold(a.Output, "yaml") {
				a.print(m, nil)
				return nil
			}
			var out struct {
				Nodes struct {
					Total                  int     `json:"total"`
					Ready                  int     `json:"ready"`
					NotReady               int     `json:"notReady"`
					CPUAllocatedPercent    float64 `json:"cpuAllocatedPercent"`
					CPUUsedPercent         float64 `json:"cpuUsedPercent"`
					MemoryAllocatedPercent float64 `json:"memoryAllocatedPercent"`
					MemoryUsedPercent      float64 `json:"memoryUsedPercent"`
				} `json:"nodes"`
				Workloads struct {
					Total    int `json:"total"`
					Running  int `json:"running"`
					Degraded int `json:"degraded"`
					Pending  int `json:"pending"`
					Failed   int `json:"failed"`
				} `json:"workloads"`
				Allocations struct {
					Total int `json:"total"`
				} `json:"allocations"`
				Intelligence struct {
					OpenRecommendations int `json:"openRecommendations"`
					Anomalies           int `json:"anomalies"`
				} `json:"intelligence"`
			}
			_ = remarshal(m, &out)
			fmt.Fprintf(a.Out, "Nodes:        %d total, %d ready, %d not ready\n", out.Nodes.Total, out.Nodes.Ready, out.Nodes.NotReady)
			fmt.Fprintf(a.Out, "CPU:          %.1f%% allocated, %.1f%% used\n", out.Nodes.CPUAllocatedPercent, out.Nodes.CPUUsedPercent)
			fmt.Fprintf(a.Out, "Memory:       %.1f%% allocated, %.1f%% used\n", out.Nodes.MemoryAllocatedPercent, out.Nodes.MemoryUsedPercent)
			fmt.Fprintf(a.Out, "Workloads:    %d total, %d running, %d degraded, %d pending, %d failed\n", out.Workloads.Total, out.Workloads.Running, out.Workloads.Degraded, out.Workloads.Pending, out.Workloads.Failed)
			fmt.Fprintf(a.Out, "Allocations:  %d\n", out.Allocations.Total)
			fmt.Fprintf(a.Out, "Intelligence: %d open recommendations, %d anomalies\n", out.Intelligence.OpenRecommendations, out.Intelligence.Anomalies)
			return nil
		},
	}
}

func (a *App) backupCmd() *cobra.Command {
	var outPath string
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Download a consistent database backup",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			rc, name, err := cl.DownloadBackup(cmd.Context())
			if err != nil {
				return err
			}
			defer rc.Close()
			if outPath == "" {
				outPath = name
			}
			f, err := os.Create(outPath)
			if err != nil {
				return err
			}
			defer f.Close()
			n, err := io.Copy(f, rc)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "Backup written to %s (%d bytes)\n", outPath, n)
			return nil
		},
	}
	cmd.Flags().StringVarP(&outPath, "file", "f", "", "destination file (default bowline-backup-<timestamp>.db)")
	return cmd
}

func (a *App) joinTokenCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "join-token",
		Short: "Print the agent join token (requires access read)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			res, err := cl.JoinToken(cmd.Context(), v1.DefaultCluster)
			if err != nil {
				return err
			}
			if s, ok := res["joinToken"].(string); ok {
				fmt.Fprintln(a.Out, s)
				return nil
			}
			a.print(res, nil)
			return nil
		},
	}
}

func (a *App) rotateTokenCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rotate-join-token",
		Short: "Rotate the agent join token (existing nodes keep their credentials)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			res, err := cl.RotateJoinToken(cmd.Context())
			if err != nil {
				return err
			}
			if s, ok := res["joinToken"].(string); ok {
				fmt.Fprintln(a.Out, s)
				return nil
			}
			a.print(res, nil)
			return nil
		},
	}
}

// remarshal converts one JSON-compatible value into another through JSON.
func remarshal(in any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
