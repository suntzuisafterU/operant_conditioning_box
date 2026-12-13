// Package scanner discovers boxes on the local network asynchronously.
// It mirrors the sequential scan in cli_client_go/main.go:222-258 but
// runs in a goroutine and uses a small worker pool so the UI stays
// responsive.
package scanner

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"rats_gui_client/internal/apiclient"
	"rats_gui_client/internal/boxstore"
)

const (
	defaultPort       = 8000
	defaultMaxIndex   = 32
	defaultMissStreak = 3
	defaultPerHostTTL = 2 * time.Second
	defaultWorkers    = 8
)

type Scanner struct {
	api   *apiclient.Client
	store *boxstore.Store
	lg    *slog.Logger

	port       int
	maxIndex   int
	missStreak int
	perHostTTL time.Duration
	workers    int
}

func New(api *apiclient.Client, store *boxstore.Store, lg *slog.Logger) *Scanner {
	if lg == nil {
		lg = slog.Default()
	}
	s := &Scanner{
		api:        api,
		store:      store,
		lg:         lg,
		port:       defaultPort,
		maxIndex:   defaultMaxIndex,
		missStreak: defaultMissStreak,
		perHostTTL: defaultPerHostTTL,
		workers:    defaultWorkers,
	}
	if p := strings.TrimSpace(os.Getenv("RATS_PORT")); p != "" {
		if parsed, err := strconv.Atoi(p); err == nil && parsed > 0 && parsed <= 65535 {
			s.port = parsed
		}
	}
	return s
}

// Result carries a completed scan outcome back to the caller.
type Result struct {
	Boxes []boxstore.Box
	Err   error
}

// Scan probes box-01.local ... box-N.local in parallel (bounded by
// workers) and writes the merged results to the shared cache.
// Discovery stops when missStreak consecutive indices fail to respond,
// so a single gap doesn't truncate the fleet.
func (s *Scanner) Scan(ctx context.Context) Result {
	s.lg.Info("scan start",
		"pattern", fmt.Sprintf("box-%%02d.local / box-%%02d on port %d", s.port),
		"range", fmt.Sprintf("box-%02d..box-%02d", 1, s.maxIndex),
		"port", s.port,
		"workers", s.workers,
		"per_host_ttl", s.perHostTTL,
		"miss_streak", s.missStreak,
	)

	// Probe in batches of `workers` so we don't queue all maxIndex
	// goroutines up front. After each batch, evaluate the trailing
	// miss streak and bail early if it's hit — saves probing the
	// whole range when fleet is small.
	probes := make([]probeResult, s.maxIndex)
	misses := 0
	scanned := 0
	for start := 1; start <= s.maxIndex; start += s.workers {
		end := start + s.workers - 1
		if end > s.maxIndex {
			end = s.maxIndex
		}
		s.lg.Debug("scan batch", "start", start, "end", end)

		var wg sync.WaitGroup
		for i := start; i <= end; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				probes[idx-1] = s.probe(ctx, idx)
			}(i)
		}
		wg.Wait()

		if err := ctx.Err(); err != nil {
			return Result{Err: err}
		}

		for i := start; i <= end; i++ {
			if probes[i-1].ok {
				misses = 0
			} else {
				misses++
			}
		}
		scanned = end
		if misses >= s.missStreak {
			s.lg.Info("scan early-stop", "after_idx", end, "miss_streak", misses)
			break
		}
	}

	// Walk in order; stop accepting hits after `missStreak` consecutive misses.
	var boxes []boxstore.Box
	misses = 0
	for i := 0; i < scanned; i++ {
		p := probes[i]
		if !p.ok {
			misses++
			if misses >= s.missStreak {
				break
			}
			continue
		}
		misses = 0
		boxes = append(boxes, p.box)
	}

	sort.SliceStable(boxes, func(i, j int) bool { return boxes[i].Host < boxes[j].Host })

	s.lg.Info("scan done", "found", len(boxes))

	if err := s.store.Save(boxes); err != nil {
		return Result{Boxes: boxes, Err: fmt.Errorf("save cache: %w", err)}
	}
	return Result{Boxes: boxes}
}

type probeResult struct {
	ok  bool
	box boxstore.Box
}

func (s *Scanner) probe(ctx context.Context, idx int) probeResult {
	hostBase := fmt.Sprintf("box-%02d", idx)
	candidates := []string{hostBase + ".local", hostBase}

	s.lg.Debug("probe", "host_base", hostBase, "candidates", candidates, "port", s.port)

	probeCtx, cancel := context.WithTimeout(ctx, s.perHostTTL)
	defer cancel()

	for _, host := range candidates {
		baseURL := fmt.Sprintf("http://%s:%d", host, s.port)
		id, err := s.api.GetIdentity(probeCtx, baseURL)
		if err != nil {
			s.lg.Debug("probe miss", "url", baseURL, "err", err)
			continue
		}
		ip := host
		if resolved := firstIPv4(probeCtx, host); resolved != "" {
			ip = resolved
		}
		s.lg.Info("probe hit", "host", hostBase, "url", baseURL, "ip", ip, "mac", id.MAC, "name", id.Name)
		return probeResult{
			ok: true,
			box: boxstore.Box{
				Host: hostBase,
				IP:   ip,
				MAC:  id.MAC,
				Name: id.Name,
			},
		}
	}
	return probeResult{ok: false}
}

func firstIPv4(ctx context.Context, host string) string {
	resolver := net.DefaultResolver
	addrs, err := resolver.LookupHost(ctx, host)
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ip := net.ParseIP(a); ip != nil && ip.To4() != nil {
			return ip.String()
		}
	}
	return ""
}
