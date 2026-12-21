package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/pkg/sdk"
)

// --- get ---

func (a *App) getCmd() *cobra.Command {
	get := &cobra.Command{Use: "get", Short: "List and inspect resources", Aliases: []string{"list"}}
	get.AddCommand(
		a.getWorkloadsCmd(), a.getNodesCmd(), a.getAllocationsCmd(), a.getEventsCmd(), a.getClustersCmd(),
		a.getRecommendationsCmd(), a.getDecisionsCmd(), a.getApprovalsCmd(), a.getActionsCmd(), a.getPoliciesCmd(),
		a.getUsersCmd(), a.getRolesCmd(), a.getRoleBindingsCmd(), a.getAuditCmd(), a.getSecretsCmd(),
	)
	return get
}

func (a *App) getWorkloadsCmd() *cobra.Command {
	var ns string
	cmd := &cobra.Command{
		Use: "workloads", Aliases: []string{"workload", "wl"}, Short: "List workloads",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListWorkloads(cmd.Context(), ns)
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAME\tPHASE\tDESIRED\tREADY\tRUNNING\tRESTARTS\tAGE\tMESSAGE")
				for _, it := range items {
					fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\t%d\t%s\t%s\n", it.Metadata.Name, it.Status.Phase, it.Spec.Replicas, it.Status.ReadyReplicas, it.Status.RunningReplicas, it.Status.RestartsTotal, age(it.Metadata.CreatedAt), truncate(it.Status.Message, 60))
				}
				tw.Flush()
			})
			return nil
		},
	}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "namespace filter")
	return cmd
}

func (a *App) getNodesCmd() *cobra.Command {
	return &cobra.Command{
		Use: "nodes", Aliases: []string{"node", "no"}, Short: "List nodes",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListNodes(cmd.Context())
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAME\tPHASE\tSCHEDULABLE\tCPU%\tMEM%\tALLOCS\tRUNTIMES\tAGE\tMESSAGE")
				for _, n := range items {
					rts := []string{}
					for _, rt := range n.Status.Runtimes {
						mark := "✗"
						if rt.Available {
							mark = "✓"
						}
						rts = append(rts, rt.Name+mark)
					}
					fmt.Fprintf(tw, "%s\t%s\t%v\t%.1f\t%.1f\t%d\t%s\t%s\t%s\n", n.Metadata.Name, n.Status.Phase, !n.Spec.Unschedulable,
						n.Status.Usage.CPUPercent, n.Status.Usage.MemoryPercent, n.Status.AllocCount, strings.Join(rts, ","), age(n.Status.RegisteredAt), truncate(n.Status.Message, 40))
				}
				tw.Flush()
			})
			return nil
		},
	}
}

func (a *App) getAllocationsCmd() *cobra.Command {
	var ns, workload, node, phase string
	cmd := &cobra.Command{
		Use: "allocations", Aliases: []string{"allocation", "alloc"}, Short: "List allocations",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListAllocations(cmd.Context(), sdk.AllocationQuery{Namespace: ns, Workload: workload, Node: node, Phase: phase})
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAME\tWORKLOAD\tNODE\tPHASE\tRESTARTS\tCPU(m)\tMEM(MiB)\tAGE\tMESSAGE")
				for _, it := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%d\t%.1f\t%s\t%s\n", it.Metadata.Name, it.Spec.Workload, it.Spec.Node, it.Status.Phase, it.Status.RestartCount, it.Status.Usage.CPUUsedMilli, float64(it.Status.Usage.MemoryUsedBytes)/(1<<20), age(it.Metadata.CreatedAt), truncate(it.Status.Message, 50))
				}
				tw.Flush()
			})
			return nil
		},
	}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "namespace filter")
	cmd.Flags().StringVar(&workload, "workload", "", "workload name filter")
	cmd.Flags().StringVar(&node, "node", "", "node name filter")
	cmd.Flags().StringVar(&phase, "phase", "", "phase filter")
	return cmd
}

func (a *App) getEventsCmd() *cobra.Command {
	var f sdk.EventQuery
	cmd := &cobra.Command{
		Use: "events", Short: "List recent events",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			if f.Limit == 0 {
				f.Limit = 100
			}
			items, err := cl.ListEvents(cmd.Context(), f)
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "TIME\tTYPE\tREASON\tKIND/NAME\tSEVERITY\tMESSAGE")
				for _, e := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s/%s\t%s\t%s\n", ts(e.Timestamp), e.Type, e.Reason, e.Kind, e.Name, e.Severity, truncate(e.Message, 90))
				}
				tw.Flush()
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&f.Kind, "kind", "", "resource kind filter")
	cmd.Flags().StringVarP(&f.Namespace, "namespace", "n", "", "namespace filter")
	cmd.Flags().StringVar(&f.Name, "name", "", "resource name filter")
	cmd.Flags().StringVar(&f.Severity, "severity", "", "severity filter (info, warning, critical)")
	cmd.Flags().IntVar(&f.Limit, "limit", 100, "maximum events")
	return cmd
}

func (a *App) getClustersCmd() *cobra.Command {
	return &cobra.Command{
		Use: "clusters", Aliases: []string{"cluster"}, Short: "List clusters",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListClusters(cmd.Context())
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAME\tHEALTH\tNODES\tREADY\tWORKLOADS\tALLOCS\tCPU\tMEMORY")
				for _, c := range items {
					fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\t%d\t%.1f%%\t%.1f%%\n", c.Metadata.Name, c.Status.Health, c.Status.NodeCount, c.Status.ReadyNodes, c.Status.WorkloadCount, c.Status.RunningAllocations, pct(c.Status.CPUScheduledMilli, c.Status.CPUCapacityMilli), pct(c.Status.MemoryScheduled, c.Status.MemoryCapacity))
				}
				tw.Flush()
			})
			return nil
		},
	}
}

func pct(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return 100 * float64(part) / float64(total)
}

func (a *App) getRecommendationsCmd() *cobra.Command {
	var f sdk.RecommendationQuery
	cmd := &cobra.Command{
		Use: "recommendations", Aliases: []string{"recommendation", "recs"}, Short: "List intelligence recommendations",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListRecommendations(cmd.Context(), f)
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "SEVERITY\tKIND\tTITLE\tRESOURCE\tSTATE\tCONF\tAGE")
				for _, r := range items {
					res := r.Spec.ResourceKind + "/" + r.Spec.ResourceName
					if r.Spec.ResourceKind == "" {
						res = "-"
					}
					state := r.Status.State
					if state == "" {
						state = "open"
					}
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%.0f%%\t%s\n", r.Spec.Severity, r.Spec.Kind, truncate(r.Spec.Title, 70), res, state, r.Spec.Confidence*100, age(r.Metadata.CreatedAt))
				}
				tw.Flush()
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&f.Kind, "kind", "", "kind filter")
	cmd.Flags().StringVar(&f.Severity, "severity", "", "severity filter")
	cmd.Flags().StringVar(&f.State, "state", "", "state filter (open, dismissed)")
	return cmd
}

func (a *App) getDecisionsCmd() *cobra.Command {
	var ns, workload string
	cmd := &cobra.Command{
		Use: "decisions", Aliases: []string{"scheduling-decisions"}, Short: "List persisted scheduling decisions",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListDecisions(cmd.Context(), ns, workload)
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "UPDATED\tALLOCATION\tWORKLOAD\tNODE\tSCHEDULED\tSTRATEGY\tREASON")
				for _, d := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\t%s\t%s\n", ts(d.Metadata.UpdatedAt), d.Spec.Allocation, d.Spec.Workload, d.Spec.Node, d.Spec.Scheduled, d.Spec.Strategy, truncate(d.Spec.Reason, 70))
				}
				tw.Flush()
			})
			return nil
		},
	}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "namespace filter")
	cmd.Flags().StringVar(&workload, "workload", "", "workload filter")
	return cmd
}

func (a *App) getApprovalsCmd() *cobra.Command {
	var state string
	cmd := &cobra.Command{
		Use: "approvals", Aliases: []string{"approval"}, Short: "List approval requests",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListApprovals(cmd.Context(), state)
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAME\tACTION\tTARGET\tSTATE\tDECIDED BY\tCREATED\tEXPIRES")
				for _, ap := range items {
					exp := "-"
					if ap.Spec.ExpiresAt != nil {
						exp = age(*ap.Spec.ExpiresAt) + " left"
					}
					fmt.Fprintf(tw, "%s\t%s\t%s/%s\t%s\t%s\t%s\t%s\n", ap.Metadata.Name, ap.Spec.Action, ap.Spec.TargetKind, ap.Spec.TargetName, ap.Status.State, orDash(ap.Status.DecidedBy), age(ap.Metadata.CreatedAt), exp)
				}
				tw.Flush()
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&state, "state", "", "state filter (pending, approved, rejected, expired, executed, failed)")
	return cmd
}

func (a *App) getActionsCmd() *cobra.Command {
	var state string
	cmd := &cobra.Command{
		Use: "actions", Short: "List autonomous action records",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListActions(cmd.Context(), state)
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "TIME\tACTION\tTARGET\tMODE\tSTATE\tPOLICY\tRESULT")
				for _, it := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s/%s\t%s\t%s\t%s\t%s\n", ts(it.Metadata.CreatedAt), it.Spec.Action, it.Spec.TargetKind, it.Spec.TargetName, it.Spec.Mode, it.Status.State, it.Spec.Policy, truncate(firstNonEmpty(it.Status.Result, it.Status.Error), 60))
				}
				tw.Flush()
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&state, "state", "", "state filter")
	return cmd
}

func (a *App) getPoliciesCmd() *cobra.Command {
	return &cobra.Command{
		Use: "policies", Aliases: []string{"policy", "automation-policies"}, Short: "List automation policies",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListPolicies(cmd.Context())
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAME\tENABLED\tMODE\tALLOWED ACTIONS\tAPPROVAL REQUIRED\tMAX/H\tUPDATED")
				for _, p := range items {
					fmt.Fprintf(tw, "%s\t%v\t%s\t%s\t%s\t%d\t%s\n", p.Metadata.Name, p.Spec.Enabled, p.Spec.Mode, strings.Join(p.Spec.AllowedActions, ","), orDash(strings.Join(p.Spec.RequireApprovalFor, ",")), p.Spec.MaxActionsPerHour, ts(p.Metadata.UpdatedAt))
				}
				tw.Flush()
			})
			return nil
		},
	}
}

func (a *App) getUsersCmd() *cobra.Command {
	return &cobra.Command{
		Use: "users", Short: "List users",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListUsers(cmd.Context())
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAME\tDISPLAY NAME\tROLES\tDISABLED\tCREATED")
				for _, u := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%v\t%s\n", u.Metadata.Name, orDash(u.Spec.DisplayName), strings.Join(u.Roles, ","), u.Spec.Disabled, ts(u.Metadata.CreatedAt))
				}
				tw.Flush()
			})
			return nil
		},
	}
}

func (a *App) getRolesCmd() *cobra.Command {
	return &cobra.Command{
		Use: "roles", Short: "List roles",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListRoles(cmd.Context())
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAME\tRULES\tDESCRIPTION")
				for _, r := range items {
					rules := []string{}
					for _, ru := range r.Spec.Rules {
						rules = append(rules, strings.Join(ru.Resources, ",")+":"+strings.Join(ru.Verbs, ","))
					}
					fmt.Fprintf(tw, "%s\t%d\t%s\n", r.Metadata.Name, len(r.Spec.Rules), truncate(r.Spec.Description, 70))
					_ = rules
				}
				tw.Flush()
			})
			return nil
		},
	}
}

func (a *App) getRoleBindingsCmd() *cobra.Command {
	return &cobra.Command{
		Use: "rolebindings", Aliases: []string{"rolebinding"}, Short: "List role bindings",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListRoleBindings(cmd.Context())
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAME\tSUBJECTS\tROLE")
				for _, b := range items {
					subs := []string{}
					for _, s := range b.Spec.Subjects {
						subs = append(subs, s.Kind+":"+s.Name)
					}
					fmt.Fprintf(tw, "%s\t%s\t%s\n", b.Metadata.Name, strings.Join(subs, ","), b.Spec.RoleRef.Name)
				}
				tw.Flush()
			})
			return nil
		},
	}
}

func (a *App) getAuditCmd() *cobra.Command {
	var f sdk.AuditQuery
	cmd := &cobra.Command{
		Use: "audit", Short: "Query audit records",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			if f.Limit == 0 {
				f.Limit = 100
			}
			items, err := cl.ListAudit(cmd.Context(), f)
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "TIME\tACTOR\tVERB\tRESOURCE\tNAME\tRESULT\tMESSAGE")
				for _, r := range items {
					target := r.Namespace + "/" + r.Name
					if r.Name == "" {
						target = "-"
					}
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", ts(r.Time), r.Actor, r.Verb, r.Resource, target, r.Result, truncate(r.Message, 50))
				}
				tw.Flush()
			})
			return nil
		},
	}
	cmd.Flags().StringVar(&f.Actor, "actor", "", "actor filter")
	cmd.Flags().StringVar(&f.Resource, "resource", "", "resource filter")
	cmd.Flags().StringVar(&f.Verb, "verb", "", "verb filter")
	cmd.Flags().IntVar(&f.Limit, "limit", 100, "maximum records")
	return cmd
}

func (a *App) getSecretsCmd() *cobra.Command {
	var ns string
	cmd := &cobra.Command{
		Use: "secrets", Aliases: []string{"secret"}, Short: "List secrets (metadata and key names only)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			items, err := cl.ListSecrets(cmd.Context(), ns)
			if err != nil {
				return err
			}
			a.print(items, func(w io.Writer) {
				tw := newTab(w)
				fmt.Fprintln(tw, "NAMESPACE\tNAME\tTYPE\tKEYS\tAGE")
				for _, s := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.Metadata.Namespace, s.Metadata.Name, s.Spec.Type, strings.Join(s.Spec.Keys, ","), age(s.Metadata.CreatedAt))
				}
				tw.Flush()
			})
			return nil
		},
	}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "namespace filter")
	return cmd
}

// --- describe ---

func (a *App) describeCmd() *cobra.Command {
	desc := &cobra.Command{Use: "describe", Short: "Show detailed information about a resource"}
	desc.AddCommand(&cobra.Command{
		Use: "workload NAME", Args: cobra.ExactArgs(1), Short: "Describe a workload",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ns, name := defaultNamespace(args[0])
			wl, err := cl.GetWorkload(cmd.Context(), ns, name)
			if err != nil {
				return err
			}
			if strings.EqualFold(a.Output, "json") || strings.EqualFold(a.Output, "yaml") {
				a.print(wl, nil)
				return nil
			}
			fmt.Fprintf(a.Out, "Name:        %s/%s\n", wl.Metadata.Namespace, wl.Metadata.Name)
			fmt.Fprintf(a.Out, "Phase:       %s\n", wl.Status.Phase)
			fmt.Fprintf(a.Out, "Runtime:     %s\n", wl.Spec.Runtime)
			fmt.Fprintf(a.Out, "Image:       %s\n", orDash(wl.Spec.Image))
			fmt.Fprintf(a.Out, "Command:     %s\n", orDash(strings.Join(append(append([]string{}, wl.Spec.Command...), wl.Spec.Args...), " ")))
			fmt.Fprintf(a.Out, "Replicas:    %d desired, %d ready, %d running, %d pending, %d failed\n", wl.Spec.Replicas, wl.Status.ReadyReplicas, wl.Status.RunningReplicas, wl.Status.PendingReplicas, wl.Status.FailedReplicas)
			fmt.Fprintf(a.Out, "Restarts:    %d\n", wl.Status.RestartsTotal)
			fmt.Fprintf(a.Out, "Resources:   requests cpu=%dm mem=%s; limits cpu=%dm mem=%s\n", wl.Spec.Resources.Requests.CPU, fmtMiB(wl.Spec.Resources.Requests.Memory), wl.Spec.Resources.Limits.CPU, fmtMiB(wl.Spec.Resources.Limits.Memory))
			fmt.Fprintf(a.Out, "Restart:     %s   Strategy: %s   Priority: %d\n", wl.Spec.RestartPolicy, wl.Spec.SchedulingStrategy, wl.Spec.Priority)
			if wl.Status.Message != "" {
				fmt.Fprintf(a.Out, "Message:     %s\n", wl.Status.Message)
			}
			if len(wl.Status.Conditions) > 0 {
				fmt.Fprintln(a.Out, "\nConditions:")
				for _, c := range wl.Status.Conditions {
					fmt.Fprintf(a.Out, "  %s=%s (%s) %s\n", c.Type, c.Status, c.Reason, c.Message)
				}
			}
			allocs, err := cl.ListAllocations(cmd.Context(), sdk.AllocationQuery{Namespace: ns, Workload: name})
			if err == nil && len(allocs) > 0 {
				fmt.Fprintln(a.Out, "\nAllocations:")
				tw := newTab(a.Out)
				fmt.Fprintln(tw, "  NAME\tNODE\tPHASE\tRESTARTS\tAGE\tMESSAGE")
				for _, al := range allocs {
					fmt.Fprintf(tw, "  %s\t%s\t%s\t%d\t%s\t%s\n", al.Metadata.Name, orDash(al.Spec.Node), al.Status.Phase, al.Status.RestartCount, age(al.Metadata.CreatedAt), truncate(al.Status.Message, 60))
				}
				tw.Flush()
			}
			return nil
		},
	})
	desc.AddCommand(&cobra.Command{
		Use: "node NAME", Args: cobra.ExactArgs(1), Short: "Describe a node",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			n, err := cl.GetNode(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if strings.EqualFold(a.Output, "json") || strings.EqualFold(a.Output, "yaml") {
				a.print(n, nil)
				return nil
			}
			fmt.Fprintf(a.Out, "Name:         %s\n", n.Metadata.Name)
			fmt.Fprintf(a.Out, "Phase:        %s   Unschedulable: %v %s\n", n.Status.Phase, n.Spec.Unschedulable, n.Spec.CordonReason)
			fmt.Fprintf(a.Out, "Cluster:      %s\n", orDash(n.Spec.Cluster))
			fmt.Fprintf(a.Out, "Heartbeat:    %s ago (%s)\n", age(n.Status.HeartbeatAt), ts(n.Status.HeartbeatAt))
			fmt.Fprintf(a.Out, "Capacity:     cpu=%dm mem=%s gpu=%d\n", n.Status.Capacity.CPU, fmtMiB(n.Status.Capacity.Memory), n.Status.Capacity.GPU)
			fmt.Fprintf(a.Out, "Allocatable:  cpu=%dm mem=%s gpu=%d\n", n.Status.Allocatable.CPU, fmtMiB(n.Status.Allocatable.Memory), n.Status.Allocatable.GPU)
			fmt.Fprintf(a.Out, "Allocated:    cpu=%dm mem=%s (%d allocations)\n", n.Status.Allocated.CPU, fmtMiB(n.Status.Allocated.Memory), n.Status.AllocCount)
			fmt.Fprintf(a.Out, "Usage:        cpu=%.1f%% mem=%.1f%%\n", n.Status.Usage.CPUPercent, n.Status.Usage.MemoryPercent)
			fmt.Fprintf(a.Out, "System:       %s %s %s, %s, host %s\n", n.Status.SystemInfo.OS, n.Status.SystemInfo.Arch, n.Status.SystemInfo.KernelVersion, orDash(n.Status.SystemInfo.CPUModel), orDash(n.Status.SystemInfo.Hostname))
			if len(n.Metadata.Labels) > 0 {
				fmt.Fprintln(a.Out, "Labels:")
				for k, v := range n.Metadata.Labels {
					fmt.Fprintf(a.Out, "  %s=%s\n", k, v)
				}
			}
			fmt.Fprintln(a.Out, "Runtimes:")
			for _, rt := range n.Status.Runtimes {
				state := "unavailable"
				if rt.Available {
					state = "available"
				}
				fmt.Fprintf(a.Out, "  %s: %s (version %s) %s\n", rt.Name, state, orDash(rt.Version), rt.Message)
			}
			if n.Status.Message != "" {
				fmt.Fprintf(a.Out, "Message:      %s\n", n.Status.Message)
			}
			return nil
		},
	})
	desc.AddCommand(&cobra.Command{
		Use: "allocation NAME", Args: cobra.ExactArgs(1), Short: "Describe an allocation and its diagnosis",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ns, name := defaultNamespace(args[0])
			al, err := cl.GetAllocation(cmd.Context(), ns, name)
			if err != nil {
				return err
			}
			if strings.EqualFold(a.Output, "json") || strings.EqualFold(a.Output, "yaml") {
				a.print(al, nil)
				return nil
			}
			fmt.Fprintf(a.Out, "Name:        %s/%s\n", al.Metadata.Namespace, al.Metadata.Name)
			fmt.Fprintf(a.Out, "Workload:    %s\n", al.Spec.Workload)
			fmt.Fprintf(a.Out, "Node:        %s\n", orDash(al.Spec.Node))
			fmt.Fprintf(a.Out, "Runtime:     %s\n", al.Spec.Runtime)
			fmt.Fprintf(a.Out, "Phase:       %s\n", al.Status.Phase)
			fmt.Fprintf(a.Out, "Restarts:    %d   Attempt: %d\n", al.Status.RestartCount, al.Status.Attempt)
			fmt.Fprintf(a.Out, "PID:         %d   Container: %s\n", al.Status.PID, orDash(al.Status.ContainerID))
			fmt.Fprintf(a.Out, "Usage:       cpu=%dm mem=%s\n", al.Status.Usage.CPUUsedMilli, fmtMiB(al.Status.Usage.MemoryUsedBytes))
			if al.Status.FailureReason != "" {
				fmt.Fprintf(a.Out, "Failure:     %s: %s\n", al.Status.FailureReason, al.Status.Message)
			} else if al.Status.Message != "" {
				fmt.Fprintf(a.Out, "Message:     %s\n", al.Status.Message)
			}
			if al.Status.LastFailure != nil {
				fmt.Fprintf(a.Out, "LastFailure: %s at %s on %s: %s\n", al.Status.LastFailure.Reason, ts(al.Status.LastFailure.OccurredAt), orDash(al.Status.LastFailure.Node), al.Status.LastFailure.Message)
			}
			if d, err := cl.AllocationDiagnosis(cmd.Context(), ns, name); err == nil && len(d.Hypotheses) > 0 {
				fmt.Fprintln(a.Out, "\nDiagnosis hypotheses:")
				for _, h := range d.Hypotheses {
					b, _ := json.Marshal(h)
					fmt.Fprintf(a.Out, "  %s\n", string(b))
				}
			}
			return nil
		},
	})
	return desc
}

func defaultNamespace(arg string) (string, string) {
	if ns, name, ok := strings.Cut(arg, "/"); ok {
		return ns, name
	}
	return v1.DefaultNamespace, arg
}

// --- apply / run / delete / scale ---

func parseYAMLToJSON(data []byte) (map[string]any, error) {
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse YAML: %w", err)
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func (a *App) applyCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "apply -f manifest.yaml",
		Short: "Create or update a Workload or AutomationPolicy from a YAML or JSON file",
		RunE: func(cmd *cobra.Command, args []string) error {
			if file == "" {
				return errors.New("manifest file is required: pass -f <file>")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			m, err := parseYAMLToJSON(data)
			if err != nil {
				return err
			}
			kind, _ := m["kind"].(string)
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			switch kind {
			case v1.KindWorkload:
				var wl v1.Workload
				if err := remarshal(m, &wl); err != nil {
					return err
				}
				if wl.Metadata.Namespace == "" {
					wl.Metadata.Namespace = v1.DefaultNamespace
				}
				cur, gerr := cl.GetWorkload(ctx, wl.Metadata.Namespace, wl.Metadata.Name)
				if gerr != nil {
					var apiErr *sdk.APIError
					if !errors.As(gerr, &apiErr) || apiErr.StatusCode != 404 {
						return gerr
					}
					out, err := cl.CreateWorkload(ctx, &wl)
					if err != nil {
						return err
					}
					fmt.Fprintf(a.Out, "workload/%s created (namespace %s)\n", out.Metadata.Name, out.Metadata.Namespace)
					return nil
				}
				wl.Metadata.ResourceVersion = cur.Metadata.ResourceVersion
				if wl.Metadata.ResourceVersion == 0 {
					wl.Metadata.ResourceVersion = 0
				}
				out, err := cl.UpdateWorkload(ctx, &wl)
				if err != nil {
					return err
				}
				fmt.Fprintf(a.Out, "workload/%s updated (resourceVersion %d)\n", out.Metadata.Name, out.Metadata.ResourceVersion)
				return nil
			case v1.KindAutomationPolicy:
				var p v1.AutomationPolicy
				if err := remarshal(m, &p); err != nil {
					return err
				}
				cur, gerr := cl.GetPolicy(ctx, p.Metadata.Name)
				if gerr != nil {
					var apiErr *sdk.APIError
					if !errors.As(gerr, &apiErr) || apiErr.StatusCode != 404 {
						return gerr
					}
					out, err := cl.CreatePolicy(ctx, &p)
					if err != nil {
						return err
					}
					fmt.Fprintf(a.Out, "automationpolicy/%s created\n", out.Metadata.Name)
					return nil
				}
				p.Metadata.ResourceVersion = cur.Metadata.ResourceVersion
				out, err := cl.UpdatePolicy(ctx, &p)
				if err != nil {
					return err
				}
				fmt.Fprintf(a.Out, "automationpolicy/%s updated (resourceVersion %d)\n", out.Metadata.Name, out.Metadata.ResourceVersion)
				return nil
			default:
				return fmt.Errorf("unsupported kind %q in %s (supported: Workload, AutomationPolicy)", kind, file)
			}
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "manifest file (YAML or JSON)")
	return cmd
}

func parseCPU(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if strings.HasSuffix(s, "m") {
		v, err := strconv.ParseInt(strings.TrimSuffix(s, "m"), 10, 64)
		return v, err
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid CPU quantity %q (examples: 500m, 2)", s)
	}
	return int64(v * 1000), nil
}

func parseMemory(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	units := []struct {
		suffix string
		mult   int64
	}{
		{"Gi", 1 << 30}, {"Mi", 1 << 20}, {"Ki", 1 << 10},
		{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10},
		{"G", 1_000_000_000}, {"M", 1_000_000}, {"K", 1_000},
		{"g", 1 << 30}, {"m", 1 << 20}, {"k", 1 << 10},
	}
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			v, err := strconv.ParseFloat(strings.TrimSuffix(s, u.suffix), 64)
			if err != nil {
				return 0, fmt.Errorf("invalid memory quantity %q (examples: 128Mi, 1Gi)", s)
			}
			return int64(v * float64(u.mult)), nil
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid memory quantity %q (examples: 128Mi, 1Gi)", s)
	}
	return int64(v), nil
}

type kvFlags []string

func (k *kvFlags) String() string { return strings.Join(*k, ",") }
func (k *kvFlags) Type() string   { return "strings" }
func (k *kvFlags) Set(v string) error {
	*k = append(*k, v)
	return nil
}

func kvMap(items []string) (map[string]string, error) {
	m := map[string]string{}
	for _, it := range items {
		k, v, ok := strings.Cut(it, "=")
		if !ok {
			return nil, fmt.Errorf("expected key=value, got %q", it)
		}
		m[k] = v
	}
	if len(m) == 0 {
		return nil, nil
	}
	return m, nil
}

func (a *App) runCmd() *cobra.Command {
	var (
		runtimeName, image, command, cpu, memory, restart, namespace string
		replicas                                                     int32
		args, env, selectors                                         kvFlags
	)
	cmd := &cobra.Command{
		Use:   "run NAME --command \"<command>\"",
		Short: "Create and start a workload in one step",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if command == "" && image == "" {
				return errors.New("either --command (process runtime) or --image (docker runtime) is required")
			}
			if runtimeName == "docker" && image == "" {
				return errors.New("--image is required for the docker runtime")
			}
			if runtimeName == "process" && command == "" {
				return errors.New("--command is required for the process runtime")
			}
			cpuMilli, err := parseCPU(cpu)
			if err != nil {
				return err
			}
			memBytes, err := parseMemory(memory)
			if err != nil {
				return err
			}
			envMap, err := kvMap(env)
			if err != nil {
				return err
			}
			sel, err := kvMap(selectors)
			if err != nil {
				return err
			}
			var cmdSlice []string
			if command != "" {
				if strings.HasPrefix(strings.TrimSpace(command), "[") {
					if err := json.Unmarshal([]byte(command), &cmdSlice); err != nil {
						return fmt.Errorf("--command starting with [ must be a JSON string array: %w", err)
					}
				} else {
					cmdSlice = splitCommand(command)
				}
			}
			res := v1.ResourceList{CPU: cpuMilli, Memory: memBytes}
			wl := &v1.Workload{
				TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindWorkload},
				Metadata: v1.ObjectMeta{Name: args[0], Namespace: namespace},
				Spec: v1.WorkloadSpec{
					Runtime: runtimeName, Image: image, Command: cmdSlice, Args: []string(args), Env: envMap,
					Replicas: replicas, RestartPolicy: restart, NodeSelector: sel,
					Resources: v1.ResourceRequirements{Requests: res, Limits: res},
				},
			}
			cl, err := a.Client()
			if err != nil {
				return err
			}
			out, err := cl.CreateWorkload(cmd.Context(), wl)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "workload/%s created (runtime=%s replicas=%d)\n", out.Metadata.Name, out.Spec.Runtime, out.Spec.Replicas)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&runtimeName, "runtime", v1.RuntimeProcess, "runtime: process or docker")
	f.StringVar(&image, "image", "", "container image (docker runtime)")
	f.StringVar(&command, "command", "", "command line to run, e.g. \"sh -c 'while true; do date; sleep 2; done'\"")
	f.StringVar(&namespace, "namespace", v1.DefaultNamespace, "namespace")
	f.Int32Var(&replicas, "replicas", 1, "replica count")
	f.StringVar(&cpu, "cpu", "100m", "CPU request/limit, e.g. 250m or 1")
	f.StringVar(&memory, "memory", "64Mi", "memory request/limit, e.g. 128Mi or 1Gi")
	f.StringVar(&restart, "restart", v1.RestartAlways, "restart policy: Always, OnFailure or Never")
	f.Var(&args, "arg", "additional argument (repeatable)")
	f.Var(&env, "env", "environment variable key=value (repeatable)")
	f.Var(&selectors, "node-selector", "node selector key=value (repeatable)")
	return cmd
}

func (a *App) deleteCmd() *cobra.Command {
	del := &cobra.Command{Use: "delete", Short: "Delete resources", Aliases: []string{"rm"}}
	del.AddCommand(&cobra.Command{
		Use: "workload NAME", Args: cobra.ExactArgs(1), Short: "Delete a workload and stop its allocations",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ns, name := defaultNamespace(args[0])
			res, err := cl.DeleteWorkload(cmd.Context(), ns, name)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "workload %s/%s deleted (%d allocations removed)\n", ns, name, res.AllocationsRemoved)
			return nil
		},
	})
	del.AddCommand(&cobra.Command{
		Use: "node NAME", Args: cobra.ExactArgs(1), Short: "Delete a node that is not ready",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			if err := cl.DeleteNode(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "node %s deleted\n", args[0])
			return nil
		},
	})
	del.AddCommand(&cobra.Command{
		Use: "policy NAME", Args: cobra.ExactArgs(1), Short: "Delete an automation policy",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			if err := cl.DeletePolicy(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "automation policy %s deleted\n", args[0])
			return nil
		},
	})
	del.AddCommand(&cobra.Command{
		Use: "secret NAMESPACE/NAME", Args: cobra.ExactArgs(1), Short: "Delete a secret",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ns, name := defaultNamespace(args[0])
			if err := cl.DeleteSecret(cmd.Context(), ns, name); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "secret %s/%s deleted\n", ns, name)
			return nil
		},
	})
	return del
}

func (a *App) scaleCmd() *cobra.Command {
	return &cobra.Command{
		Use: "scale NAME REPLICAS", Args: cobra.ExactArgs(2), Short: "Scale a workload",
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 0 {
				return fmt.Errorf("replicas must be a non-negative integer, got %q", args[1])
			}
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ns, name := defaultNamespace(args[0])
			wl, err := cl.ScaleWorkload(cmd.Context(), ns, name, int32(n))
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "workload %s/%s scaled to %d (phase %s)\n", ns, name, wl.Spec.Replicas, wl.Status.Phase)
			return nil
		},
	}
}

// --- logs ---

func (a *App) logsCmd() *cobra.Command {
	var (
		namespace  string
		allocation string
		tail       int
		follow     bool
	)
	cmd := &cobra.Command{
		Use:   "logs NAME",
		Short: "Show logs for a workload (all replicas) or one allocation (--allocation ns/name)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			printLine := func(l v1.LogLine) {
				fmt.Fprintf(a.Out, "%s %s %s\n", ts(l.Timestamp), orDash(l.Stream), l.Message)
			}
			if allocation != "" {
				ns, name := defaultNamespace(allocation)
				if follow {
					ws, err := cl.WorkloadStreamLogs(ctx, ns, name, tail)
					if err != nil {
						return err
					}
					return a.followStream(ctx, ws, printLine)
				}
				lines, err := cl.AllocationLogs(ctx, ns, name, tail)
				if err != nil {
					return err
				}
				for _, l := range lines {
					printLine(l)
				}
				return nil
			}
			ns, name := defaultNamespace(args[0])
			if namespace != "" {
				ns = namespace
			}
			if follow {
				ws, err := cl.WorkloadStreamLogs(ctx, ns, name, tail)
				if err != nil {
					return err
				}
				return a.followStream(ctx, ws, printLine)
			}
			lines, err := cl.WorkloadLogs(ctx, ns, name, tail)
			if err != nil {
				return err
			}
			for _, l := range lines {
				fmt.Fprintf(a.Out, "%s %s %s %s\n", ts(l.Timestamp), l.Allocation, orDash(l.Stream), l.Message)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVarP(&namespace, "namespace", "n", "", "namespace")
	f.StringVar(&allocation, "allocation", "", "show logs of one allocation (namespace/name)")
	f.IntVar(&tail, "tail", 200, "number of recent lines")
	f.BoolVarP(&follow, "follow", "f", false, "follow new log lines until interrupted")
	return cmd
}

func (a *App) followStream(ctx context.Context, rc interface{ Read([]byte) (int, error) }, printLine func(v1.LogLine)) error {
	defer func() {
		if c, ok := rc.(interface{ Close() error }); ok {
			_ = c.Close()
		}
	}()
	dec := json.NewDecoder(bufio.NewReader(rc))
	for {
		var l v1.LogLine
		if err := dec.Decode(&l); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, bufio.ErrInvalidUnreadByte) {
				continue
			}
			return nil
		}
		printLine(l)
	}
}

// --- node operations ---

func (a *App) cordonCmd() *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use: "cordon NODE", Args: cobra.ExactArgs(1), Short: "Mark a node unschedulable",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			t := true
			n, err := cl.PatchNode(cmd.Context(), args[0], sdk.NodePatch{Unschedulable: &t, CordonReason: &reason})
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "node/%s cordoned (unschedulable=%v)\n", n.Metadata.Name, n.Spec.Unschedulable)
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "cordoned by operator", "reason recorded on the node")
	return cmd
}

func (a *App) uncordonCmd() *cobra.Command {
	return &cobra.Command{
		Use: "uncordon NODE", Args: cobra.ExactArgs(1), Short: "Mark a node schedulable again",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			f := false
			empty := ""
			n, err := cl.PatchNode(cmd.Context(), args[0], sdk.NodePatch{Unschedulable: &f, CordonReason: &empty})
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "node/%s uncordoned\n", n.Metadata.Name)
			return nil
		},
	}
}

// --- approvals ---

func (a *App) approveCmd() *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use: "approve NAME", Args: cobra.ExactArgs(1), Short: "Approve a pending action and execute it",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ap, err := cl.Approve(cmd.Context(), args[0], reason)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "approval/%s state=%s: %s\n", ap.Metadata.Name, ap.Status.State, firstNonEmpty(ap.Status.Result, ap.Status.DecisionReason))
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "optional decision note")
	return cmd
}

func (a *App) rejectCmd() *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use: "reject NAME", Args: cobra.ExactArgs(1), Short: "Reject a pending action",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ap, err := cl.Reject(cmd.Context(), args[0], reason)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "approval/%s state=%s\n", ap.Metadata.Name, ap.Status.State)
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "rejected by operator", "reason for rejection")
	return cmd
}

// --- intelligence and scheduler commands ---

func (a *App) diagnoseCmd() *cobra.Command {
	return &cobra.Command{
		Use: "diagnose ALLOCATION", Args: cobra.ExactArgs(1), Short: "Show failure diagnosis hypotheses for an allocation",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ns, name := defaultNamespace(args[0])
			d, err := cl.AllocationDiagnosis(cmd.Context(), ns, name)
			if err != nil {
				return err
			}
			if strings.EqualFold(a.Output, "json") || strings.EqualFold(a.Output, "yaml") {
				a.print(d, nil)
				return nil
			}
			fmt.Fprintf(a.Out, "Allocation: %s/%s  phase=%s  failure=%s\n", d.Namespace, d.Allocation, d.Phase, orDash(d.FailureReason))
			if d.Uncertainty != "" {
				fmt.Fprintf(a.Out, "Uncertainty: %s\n", d.Uncertainty)
			}
			if len(d.Hypotheses) == 0 {
				fmt.Fprintln(a.Out, "No failure hypotheses: the allocation has not failed.")
				return nil
			}
			for i, h := range d.Hypotheses {
				b, _ := json.MarshalIndent(h, "", "  ")
				fmt.Fprintf(a.Out, "\nHypothesis %d:\n%s\n", i+1, string(b))
			}
			return nil
		},
	}
}

func (a *App) explainCmd() *cobra.Command {
	var workload string
	cmd := &cobra.Command{
		Use: "explain", Short: "Explain where a workload's next replica would be placed and why",
		RunE: func(cmd *cobra.Command, args []string) error {
			if workload == "" && len(args) > 0 {
				workload = args[0]
			}
			if workload == "" {
				return errors.New("workload name is required")
			}
			cl, err := a.Client()
			if err != nil {
				return err
			}
			ns, name := defaultNamespace(workload)
			res, err := cl.ExplainScheduling(cmd.Context(), ns, name)
			if err != nil {
				return err
			}
			a.print(res, nil)
			return nil
		},
	}
	cmd.Flags().StringVar(&workload, "workload", "", "workload name (namespace/name)")
	return cmd
}

func (a *App) simulateCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use: "simulate -f workload.yaml", Short: "Simulate placement of a proposed workload without changing state",
		RunE: func(cmd *cobra.Command, args []string) error {
			if file == "" {
				return errors.New("manifest file is required: pass -f <file>")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			m, err := parseYAMLToJSON(data)
			if err != nil {
				return err
			}
			body := map[string]any{"workload": m}
			cl, err := a.Client()
			if err != nil {
				return err
			}
			res, err := cl.SimulateScheduling(cmd.Context(), body)
			if err != nil {
				return err
			}
			a.print(res, nil)
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "proposed workload manifest")
	return cmd
}

func (a *App) riskCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use: "risk [WORKLOAD] [-f manifest.yaml]", Short: "Assess deployment risk for an existing workload or a proposed manifest",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			var res map[string]any
			switch {
			case file != "":
				data, rerr := os.ReadFile(file)
				if rerr != nil {
					return rerr
				}
				var wl v1.Workload
				if err := yaml.Unmarshal(data, &wl); err != nil {
					return err
				}
				res, err = cl.ProposedRisk(cmd.Context(), &wl)
			case len(args) == 1:
				ns, name := defaultNamespace(args[0])
				res, err = cl.WorkloadRisk(cmd.Context(), ns, name)
			default:
				return errors.New("pass a workload name or -f <manifest>")
			}
			if err != nil {
				return err
			}
			a.print(res, nil)
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "proposed workload manifest")
	return cmd
}

func (a *App) forecastCmd() *cobra.Command {
	var node string
	cmd := &cobra.Command{
		Use: "forecast", Short: "Show capacity and resource forecasts",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			res, err := cl.IntelligenceForecast(cmd.Context(), node)
			if err != nil {
				return err
			}
			a.print(res, nil)
			return nil
		},
	}
	cmd.Flags().StringVar(&node, "node", "", "node name")
	return cmd
}

func (a *App) anomaliesCmd() *cobra.Command {
	return &cobra.Command{
		Use: "anomalies", Short: "Show detected metric anomalies",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			res, err := cl.IntelligenceAnomalies(cmd.Context())
			if err != nil {
				return err
			}
			a.print(res, nil)
			return nil
		},
	}
}

func (a *App) fragmentationCmd() *cobra.Command {
	return &cobra.Command{
		Use: "fragmentation", Short: "Show resource fragmentation analysis",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			res, err := cl.IntelligenceFragmentation(cmd.Context())
			if err != nil {
				return err
			}
			a.print(res, nil)
			return nil
		},
	}
}

func (a *App) twinCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use: "twin -f scenario.json", Short: "Simulate infrastructure changes with the digital twin",
		RunE: func(cmd *cobra.Command, args []string) error {
			if file == "" {
				return errors.New("scenario file is required: pass -f <file> (JSON body for /api/v1/intelligence/twin)")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			var req any
			if err := json.Unmarshal(data, &req); err != nil {
				return fmt.Errorf("parse scenario JSON: %w", err)
			}
			cl, err := a.Client()
			if err != nil {
				return err
			}
			res, err := cl.Twin(cmd.Context(), req)
			if err != nil {
				return err
			}
			a.print(res, nil)
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "JSON scenario file")
	return cmd
}

// --- access and automation management ---

func (a *App) accessCmd() *cobra.Command {
	acc := &cobra.Command{Use: "access", Short: "Manage users, roles and role bindings"}
	var (
		username, displayName, password, role string
	)
	createUser := &cobra.Command{
		Use: "create-user NAME", Args: cobra.ExactArgs(1), Short: "Create a user and optionally bind a built-in role",
		RunE: func(cmd *cobra.Command, args []string) error {
			if password == "" {
				return errors.New("--password is required")
			}
			cl, err := a.Client()
			if err != nil {
				return err
			}
			u, err := cl.CreateUser(cmd.Context(), sdk.CreateUserRequest{Name: args[0], DisplayName: displayName, Password: password, Role: role})
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "user/%s created (roles: %s)\n", u.Metadata.Name, strings.Join(u.Roles, ","))
			return nil
		},
	}
	createUser.Flags().StringVar(&displayName, "display-name", "", "display name")
	createUser.Flags().StringVar(&password, "password", "", "initial password")
	createUser.Flags().StringVar(&role, "role", "", "built-in role to bind (cluster-admin, operator, viewer)")
	_ = username
	deleteUser := &cobra.Command{
		Use: "delete-user NAME", Args: cobra.ExactArgs(1), Short: "Delete a user",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			if err := cl.DeleteUser(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "user/%s deleted\n", args[0])
			return nil
		},
	}
	var bindUser, bindRole string
	bind := &cobra.Command{
		Use: "bind NAME", Short: "Bind a role to a user",
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := a.Client()
			if err != nil {
				return err
			}
			b := &v1.RoleBinding{
				TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindRoleBinding},
				Metadata: v1.ObjectMeta{Name: args[0]},
				Spec: v1.RoleBindingSpec{
					Subjects: []v1.Subject{{Kind: "User", Name: bindUser}},
					RoleRef:  v1.RoleRef{Kind: "Role", Name: bindRole},
				},
			}
			out, err := cl.CreateRoleBinding(cmd.Context(), b)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "rolebinding/%s created: user %s -> role %s\n", out.Metadata.Name, bindUser, bindRole)
			return nil
		},
	}
	bind.Flags().StringVar(&bindUser, "user", "", "user name")
	bind.Flags().StringVar(&bindRole, "role", "", "role name")
	acc.AddCommand(createUser, deleteUser, bind)
	return acc
}

func (a *App) automationCmd() *cobra.Command {
	auto := &cobra.Command{Use: "automation", Short: "Manage automation policies"}
	var file string
	applyPolicy := &cobra.Command{
		Use: "apply-policy -f policy.yaml", Short: "Create or update an automation policy",
		RunE: func(cmd *cobra.Command, args []string) error {
			if file == "" {
				return errors.New("policy file is required: pass -f <file>")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			var p v1.AutomationPolicy
			if err := yaml.Unmarshal(data, &p); err != nil {
				return fmt.Errorf("parse policy: %w", err)
			}
			cl, err := a.Client()
			if err != nil {
				return err
			}
			cur, gerr := cl.GetPolicy(cmd.Context(), p.Metadata.Name)
			if gerr != nil {
				var apiErr *sdk.APIError
				if !errors.As(gerr, &apiErr) || apiErr.StatusCode != 404 {
					return gerr
				}
				out, err := cl.CreatePolicy(cmd.Context(), &p)
				if err != nil {
					return err
				}
				fmt.Fprintf(a.Out, "automationpolicy/%s created\n", out.Metadata.Name)
				return nil
			}
			p.Metadata.ResourceVersion = cur.Metadata.ResourceVersion
			out, err := cl.UpdatePolicy(cmd.Context(), &p)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "automationpolicy/%s updated\n", out.Metadata.Name)
			return nil
		},
	}
	applyPolicy.Flags().StringVarP(&file, "file", "f", "", "policy manifest")
	var enabled bool
	toggle := &cobra.Command{
		Use: "enable|disable NAME", Short: "Enable or disable an automation policy",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch args[0] {
			case "enable":
				enabled = true
			case "disable":
				enabled = false
			default:
				return fmt.Errorf("unknown subcommand %q (use enable or disable)", args[0])
			}
			cl, err := a.Client()
			if err != nil {
				return err
			}
			p, err := cl.GetPolicy(cmd.Context(), args[1])
			if err != nil {
				return err
			}
			p.Spec.Enabled = enabled
			out, err := cl.UpdatePolicy(cmd.Context(), p)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "automationpolicy/%s enabled=%v\n", out.Metadata.Name, out.Spec.Enabled)
			return nil
		},
	}
	auto.AddCommand(applyPolicy, toggle)
	return auto
}

// splitCommand splits a command line into words, honouring single and double
// quotes and backslash escapes (for example sh -c 'echo hello world').
func splitCommand(s string) []string {
	var out []string
	var cur strings.Builder
	inWord := false
	var quote rune
	escaped := false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
			inWord = true
		case r == '\\' && quote != '\'':
			escaped = true
			inWord = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			inWord = true
		case r == '\'' || r == '"':
			quote = r
			inWord = true
		case r == ' ' || r == '\t' || r == '\n':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

var _ = time.Now
