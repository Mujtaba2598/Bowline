// Package scheduling provides distributed scheduling primitives that wrap the
// existing pkg/scheduler without modifying it.
package scheduling

import (
	"fmt"
	"sync"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

// ResourceAccountant tracks reserved and allocated resources per node.
type ResourceAccountant struct {
	mu       sync.Mutex
	capacity map[string]v1.ResourceList
	used     map[string]v1.ResourceList
	reserved map[string]v1.ResourceList
}

// NewAccountant creates an accountant with node capacities.
func NewAccountant(caps map[string]v1.ResourceList) *ResourceAccountant {
	a := &ResourceAccountant{
		capacity: map[string]v1.ResourceList{},
		used:     map[string]v1.ResourceList{},
		reserved: map[string]v1.ResourceList{},
	}
	for k, v := range caps {
		a.capacity[k] = v
		a.used[k] = v1.ResourceList{}
		a.reserved[k] = v1.ResourceList{}
	}
	return a
}

func addRL(a, b v1.ResourceList) v1.ResourceList {
	return v1.ResourceList{CPU: a.CPU + b.CPU, Memory: a.Memory + b.Memory}
}

func subRL(a, b v1.ResourceList) v1.ResourceList {
	return v1.ResourceList{CPU: a.CPU - b.CPU, Memory: a.Memory - b.Memory}
}

func leRL(a, b v1.ResourceList) bool {
	return a.CPU <= b.CPU && a.Memory <= b.Memory
}

// Reserve tentatively reserves resources on a node. Returns error if
// insufficient capacity considering used + reserved.
func (a *ResourceAccountant) Reserve(node string, req v1.ResourceList) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	cap, ok := a.capacity[node]
	if !ok {
		return fmt.Errorf("unknown node %s", node)
	}
	total := addRL(a.used[node], a.reserved[node])
	if !leRL(addRL(total, req), cap) {
		return fmt.Errorf("insufficient capacity on %s", node)
	}
	a.reserved[node] = addRL(a.reserved[node], req)
	return nil
}

// Commit converts a reservation into used. If not reserved, adds to used.
func (a *ResourceAccountant) Commit(node string, req v1.ResourceList) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.used[node] = addRL(a.used[node], req)
	// remove from reserved if present
	r := a.reserved[node]
	if leRL(req, r) {
		a.reserved[node] = subRL(r, req)
	}
}

// Release frees used resources.
func (a *ResourceAccountant) Release(node string, req v1.ResourceList) {
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.used[node]
	nu := subRL(u, req)
	if nu.CPU < 0 {
		nu.CPU = 0
	}
	if nu.Memory < 0 {
		nu.Memory = 0
	}
	a.used[node] = nu
}

// CancelReservation frees a reservation.
func (a *ResourceAccountant) CancelReservation(node string, req v1.ResourceList) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.reserved[node]
	nr := subRL(r, req)
	if nr.CPU < 0 {
		nr.CPU = 0
	}
	if nr.Memory < 0 {
		nr.Memory = 0
	}
	a.reserved[node] = nr
}

// Available returns remaining capacity on a node.
func (a *ResourceAccountant) Available(node string) (v1.ResourceList, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cap, ok := a.capacity[node]
	if !ok {
		return v1.ResourceList{}, false
	}
	total := addRL(a.used[node], a.reserved[node])
	return subRL(cap, total), true
}

// Snapshot returns a copy of used and reserved.
func (a *ResourceAccountant) Snapshot() map[string]struct {
	Used     v1.ResourceList
	Reserved v1.ResourceList
	Capacity v1.ResourceList
} {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]struct {
		Used     v1.ResourceList
		Reserved v1.ResourceList
		Capacity v1.ResourceList
	}{}
	for k := range a.capacity {
		out[k] = struct {
			Used     v1.ResourceList
			Reserved v1.ResourceList
			Capacity v1.ResourceList
		}{Used: a.used[k], Reserved: a.reserved[k], Capacity: a.capacity[k]}
	}
	return out
}
