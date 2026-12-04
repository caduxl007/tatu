// Package status collects system health metrics (read-only).
package status

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	hostnameOnce   sync.Once
	cachedHostname string
)

// MinInterval avoids hammering the system with an overly aggressive watch.
const MinInterval = 250 * time.Millisecond

// Watch emits periodic snapshots until the context is cancelled
// (NDJSON pattern: one JSON line per snapshot). Degrades like Collect:
// a failing collector becomes collect_errors, it does not bring the stream down.
func Watch(ctx context.Context, interval time.Duration, emit func(*Snapshot)) error {
	if interval < MinInterval {
		interval = MinInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		// Ticker and cancellation may be ready together (slow collection);
		// select picks at random — once cancelled, it never emits again.
		if ctx.Err() != nil {
			return nil
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		emit(Collect(cctx))
		cancel()
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// Disk holds the info of a volume.
type Disk struct {
	MountPoint string  `json:"mount_point"`
	TotalBytes uint64  `json:"total_bytes"`
	FreeBytes  uint64  `json:"free_bytes"`
	UsedPct    float64 `json:"used_percent"`
}

// Memory holds memory info (vm_stat pages).
type Memory struct {
	TotalBytes  uint64  `json:"total_bytes"`
	UsedBytes   uint64  `json:"used_bytes"`
	UsedPercent float64 `json:"used_percent"`
}

// Snapshot is the output of `status --json`.
type Snapshot struct {
	Host        string    `json:"host"`
	Time        time.Time `json:"time"`
	Disks       []Disk    `json:"disks"`
	Memory      *Memory   `json:"memory,omitempty"`
	CollectErrs []string  `json:"collect_errors,omitempty"`
}

// Collect gathers metrics with a short timeout; degrades instead of failing.
// The hostname is cached (sync.Once): it does not change during the process
// and watch emits snapshots every 2s without re-running it on each tick.
func Collect(ctx context.Context) *Snapshot {
	s := &Snapshot{Time: time.Now().UTC()}
	hostnameOnce.Do(func() {
		if h, err := osHostname(); err == nil {
			cachedHostname = h
		}
	})
	s.Host = cachedHostname
	for _, mp := range []string{"/"} {
		if d, err := diskFor(mp); err == nil {
			s.Disks = append(s.Disks, d)
		} else {
			s.CollectErrs = append(s.CollectErrs, "disk: "+err.Error())
		}
	}
	if m, err := memory(ctx); err == nil {
		s.Memory = m
	} else {
		s.CollectErrs = append(s.CollectErrs, "memory: "+err.Error())
	}
	return s
}

func diskFor(mount string) (Disk, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(mount, &st); err != nil {
		return Disk{}, err
	}
	total := uint64(st.Bsize) * st.Blocks
	free := uint64(st.Bsize) * st.Bavail
	used := float64(total-free) / float64(total) * 100
	return Disk{MountPoint: mount, TotalBytes: total, FreeBytes: free, UsedPct: used}, nil
}

// memory uses sysctl hw.memsize + vm_stat (with a context). The page size
// comes from vm_stat ITSELF ("page size of N bytes") — a hardcoded 16KB
// multiplied the used RAM by 4x on Intel (4KB pages).
func memory(ctx context.Context) (*Memory, error) {
	total, err := sysctlUint64(ctx, "hw.memsize")
	if err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, "vm_stat").Output()
	if err != nil {
		return nil, err
	}
	pages, pageSize := parseVMStat(string(out))
	if pages == 0 {
		return nil, errors.New("vm_stat: no page counts parsed")
	}
	if pageSize == 0 {
		pageSize = 16384 // documented fallback; ARM uses 16K
	}
	used := pages * pageSize
	if used > total {
		used = total
	}
	return &Memory{
		TotalBytes:  total,
		UsedBytes:   used,
		UsedPercent: float64(used) / float64(total) * 100,
	}, nil
}

// parseVMStat sums used pages (active + inactive + wired + speculative)
// and extracts the page size from the header ("page size of 4096 bytes").
func parseVMStat(out string) (sum, pageSize uint64) {
	for _, line := range splitLines(out) {
		// header: "Mach VM page size of 4096 bytes" or similar
		if idx := strings.Index(line, "page size of "); idx >= 0 {
			pageSize = parseLeadingUint(line[idx+len("page size of "):])
		}
	}
	for _, key := range []string{"Pages active", "Pages inactive", "Pages wired down", "Pages speculative"} {
		for _, line := range splitLines(out) {
			if len(line) > len(key) && line[:len(key)] == key {
				var n uint64
				for i := len(key); i < len(line); i++ {
					if line[i] >= '0' && line[i] <= '9' {
						n = n*10 + uint64(line[i]-'0')
					} else if n > 0 {
						break
					}
				}
				sum += n
				break
			}
		}
	}
	return sum, pageSize
}

// parseLeadingUint reads the leading digits of s (0 if there are none).
func parseLeadingUint(s string) uint64 {
	var v uint64
	for i := 0; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		v = v*10 + uint64(s[i]-'0')
	}
	return v
}

func sysctlUint64(ctx context.Context, name string) (uint64, error) {
	out, err := exec.CommandContext(ctx, "sysctl", "-n", name).Output()
	if err != nil {
		return 0, err
	}
	var v uint64
	for _, b := range out {
		if b >= '0' && b <= '9' {
			v = v*10 + uint64(b-'0')
		}
	}
	if v == 0 {
		return 0, errors.New("sysctl: no numeric value for " + name)
	}
	return v, nil
}

func osHostname() (string, error) {
	out, err := exec.Command("hostname").Output()
	if err != nil {
		return "", err
	}
	h := string(out)
	if len(h) > 0 && h[len(h)-1] == '\n' {
		h = h[:len(h)-1]
	}
	return h, nil
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
