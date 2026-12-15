// Package ipv6pool keeps the local IPv6 address pool.
//
// Rust source: src/rust/src/ipv6_pool.rs.
// Startup adds addresses on the configured NIC. Shutdown removes the ones
// this process added. Enumeration helpers live in pkg/utils.
package ipv6pool

import (
	"context"
	"math/rand/v2"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/utils"
)

// System commands and sleeps are variables so tests can replace them without
// touching the host's network interfaces or waiting on real timers.
var (
	localIPv6Addresses     = utils.LocalIPv6Addresses
	configureIPv6Addresses = utils.ConfigureIPv6Addresses
	isPublicIPv6           = utils.IsPublicIPv6
	removeIPv6Address      = removeIPv6AddressImpl
	sleep                  = sleepWithContext
)

func removeIPv6AddressImpl(address, adapter string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("netsh", "interface", "ipv6", "delete", "address", adapter, address, "store=active")
	} else {
		cmd = exec.Command("ip", "-6", "addr", "del", address, "dev", adapter)
	}
	return cmd.Run()
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return false
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type maintenanceRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Pool is the set of local IPv6 addresses used as outbound bind addresses.
type Pool struct {
	cfg *config.Handle

	mu              sync.RWMutex
	activeAddresses map[string]time.Time
	systemAddresses []string
	lastPrefix      string
	addedAddresses  map[string]string // address -> adapter, added by this process

	lifeMu sync.Mutex
	run    *maintenanceRun
}

// New creates an empty pool backed by cfg.
func New(cfg *config.Handle) *Pool {
	if cfg == nil {
		cfg = config.NewHandle(config.Default())
	}
	return &Pool{
		cfg:             cfg,
		activeAddresses: make(map[string]time.Time),
		addedAddresses:  make(map[string]string),
	}
}

func (p *Pool) poolConfig() config.AppConfig {
	if p == nil || p.cfg == nil {
		return config.Default()
	}
	return p.cfg.Snapshot()
}

func extractPrefix(address string) string {
	parts := strings.Split(address, ":")
	if len(parts) > 4 {
		parts = parts[:4]
	}
	return strings.Join(parts, ":")
}

func (p *Pool) refreshSystemAddresses() {
	all := localIPv6Addresses()
	public := make([]string, 0, len(all))
	for _, addr := range all {
		if isPublicIPv6(addr) {
			public = append(public, addr)
		}
	}
	p.mu.Lock()
	p.systemAddresses = public
	p.mu.Unlock()
}

// Initialize verifies the system addresses, tops up the pool to the configured
// size, and starts the maintenance loop.
func (p *Pool) Initialize(ctx context.Context) bool {
	if p == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := p.poolConfig()
	if !cfg.Proxy.LocalIPv6Pool.Enable {
		return false
	}

	p.refreshSystemAddresses()

	p.mu.RLock()
	if len(p.systemAddresses) == 0 {
		p.mu.RUnlock()
		return false
	}
	first := p.systemAddresses[0]
	addrs := append([]string(nil), p.systemAddresses...)
	p.mu.RUnlock()

	prefix := extractPrefix(first)
	p.mu.Lock()
	p.lastPrefix = prefix
	p.mu.Unlock()

	verified := 0
	for _, addr := range addrs {
		if !isPublicIPv6(addr) {
			continue
		}
		p.mu.Lock()
		if p.activeAddresses == nil {
			p.activeAddresses = make(map[string]time.Time)
		}
		p.activeAddresses[addr] = time.Now()
		p.mu.Unlock()
		verified++
	}
	if verified == 0 {
		return false
	}

	current := p.AddressCount()
	poolSize := cfg.Proxy.LocalIPv6Pool.PoolNum
	if current < poolSize {
		p.addAddresses(ctx, poolSize-current)
	}

	p.StartMaintenance(ctx)
	return true
}

func (p *Pool) addAddresses(ctx context.Context, count int) int {
	if count <= 0 {
		return 0
	}
	if ctx == nil {
		ctx = context.Background()
	}

	p.mu.RLock()
	prefix := p.lastPrefix
	p.mu.RUnlock()
	if prefix == "" {
		return 0
	}

	networkCard := p.poolConfig().Proxy.LocalIPv6Pool.IPv6NetworkCard
	added := 0
	maxAttempts := count * 3
	attempts := 0

	for added < count && attempts < maxAttempts {
		attempts++

		p.mu.RLock()
		oldSystem := make(map[string]struct{}, len(p.systemAddresses))
		for _, addr := range p.systemAddresses {
			oldSystem[addr] = struct{}{}
		}
		p.mu.RUnlock()

		_ = configureIPv6Addresses(prefix, 1, networkCard)
		if !sleep(ctx, 500*time.Millisecond) {
			break
		}

		p.refreshSystemAddresses()

		p.mu.Lock()
		var newAddr string
		for _, addr := range p.systemAddresses {
			if _, ok := oldSystem[addr]; ok {
				continue
			}
			if _, ok := p.activeAddresses[addr]; ok {
				continue
			}
			newAddr = addr
			break
		}
		if newAddr != "" && isPublicIPv6(newAddr) {
			if p.activeAddresses == nil {
				p.activeAddresses = make(map[string]time.Time)
			}
			if p.addedAddresses == nil {
				p.addedAddresses = make(map[string]string)
			}
			p.activeAddresses[newAddr] = time.Now()
			p.addedAddresses[newAddr] = networkCard
			added++
		}
		p.mu.Unlock()

		if added < count {
			if !sleep(ctx, 500*time.Millisecond) {
				break
			}
		}
	}

	return added
}

func (p *Pool) cleanupInvalidAddresses() int {
	p.refreshSystemAddresses()

	p.mu.Lock()
	defer p.mu.Unlock()
	systemSet := make(map[string]struct{}, len(p.systemAddresses))
	for _, addr := range p.systemAddresses {
		systemSet[addr] = struct{}{}
	}
	removed := 0
	for addr := range p.activeAddresses {
		if _, ok := systemSet[addr]; !ok {
			delete(p.activeAddresses, addr)
			delete(p.addedAddresses, addr)
			removed++
		}
	}
	return removed
}

func (p *Pool) checkPrefixChange() bool {
	p.mu.RLock()
	sys := append([]string(nil), p.systemAddresses...)
	p.mu.RUnlock()
	if len(sys) == 0 {
		return false
	}

	currentPrefix := extractPrefix(sys[0])

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lastPrefix == currentPrefix {
		return false
	}
	p.lastPrefix = currentPrefix
	p.activeAddresses = make(map[string]time.Time)
	for _, addr := range sys {
		if extractPrefix(addr) == currentPrefix {
			p.activeAddresses[addr] = time.Now()
		}
	}
	return true
}

func (p *Pool) maintainPool(ctx context.Context) {
	p.cleanupInvalidAddresses()
	p.checkPrefixChange()

	current := p.AddressCount()
	poolSize := p.poolConfig().Proxy.LocalIPv6Pool.PoolNum
	if current < poolSize {
		p.addAddresses(ctx, poolSize-current)
	}
}

// StartMaintenance starts the periodic cleanup and top-up loop. It is a no-op
// if the loop is already running.
func (p *Pool) StartMaintenance(ctx context.Context) {
	if p == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	p.lifeMu.Lock()
	if p.run != nil {
		p.lifeMu.Unlock()
		return
	}
	loopCtx, cancel := context.WithCancel(ctx)
	run := &maintenanceRun{cancel: cancel, done: make(chan struct{})}
	p.run = run
	p.lifeMu.Unlock()

	intervalSeconds := p.poolConfig().Proxy.LocalIPv6Pool.CheckInterval
	if intervalSeconds < 1 {
		intervalSeconds = 1
	}
	interval := time.Duration(intervalSeconds) * time.Second

	go func() {
		defer close(run.done)
		defer func() {
			p.lifeMu.Lock()
			if p.run == run {
				p.run = nil
			}
			p.lifeMu.Unlock()
		}()

		timer := time.NewTimer(interval)
		defer timer.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-timer.C:
				p.maintainPool(loopCtx)
				if loopCtx.Err() != nil {
					return
				}
				secs := p.poolConfig().Proxy.LocalIPv6Pool.CheckInterval
				if secs < 1 {
					secs = 1
				}
				timer.Reset(time.Duration(secs) * time.Second)
			}
		}
	}()
}

// StopMaintenance stops the maintenance loop and waits for it to exit.
func (p *Pool) StopMaintenance() {
	if p == nil {
		return
	}
	p.lifeMu.Lock()
	run := p.run
	if run != nil {
		p.run = nil
	}
	p.lifeMu.Unlock()
	if run == nil {
		return
	}
	run.cancel()
	<-run.done
}

// RandomAddress returns a random active address, or false when the pool is
// empty.
func (p *Pool) RandomAddress(ctx context.Context) (string, bool) {
	if p == nil {
		return "", false
	}
	p.mu.RLock()
	if len(p.activeAddresses) == 0 {
		p.mu.RUnlock()
		return "", false
	}
	addrs := make([]string, 0, len(p.activeAddresses))
	for addr := range p.activeAddresses {
		addrs = append(addrs, addr)
	}
	p.mu.RUnlock()
	return addrs[rand.IntN(len(addrs))], true
}

// AddressCount returns the number of active addresses.
func (p *Pool) AddressCount() int {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.activeAddresses)
}

// AllAddresses returns a copy of the active addresses.
func (p *Pool) AllAddresses() []string {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	addrs := make([]string, 0, len(p.activeAddresses))
	for addr := range p.activeAddresses {
		addrs = append(addrs, addr)
	}
	return addrs
}

// NextUnblocked returns a random active address whose blocked entry is missing
// or expired.
func (p *Pool) NextUnblocked(ctx context.Context, blocked map[string]time.Time) (string, bool) {
	if p == nil {
		return "", false
	}
	now := time.Now()
	p.mu.RLock()
	candidates := make([]string, 0, len(p.activeAddresses))
	for addr := range p.activeAddresses {
		if until, ok := blocked[addr]; ok && until.After(now) {
			continue
		}
		candidates = append(candidates, addr)
	}
	p.mu.RUnlock()
	if len(candidates) == 0 {
		return "", false
	}
	return candidates[rand.IntN(len(candidates))], true
}

// Init creates and initializes a pool when the local IPv6 pool is enabled.
func Init(ctx context.Context, cfg *config.Handle) *Pool {
	if cfg == nil {
		return nil
	}
	if !cfg.Snapshot().Proxy.LocalIPv6Pool.Enable {
		return nil
	}
	pool := New(cfg)
	if !pool.Initialize(ctx) {
		return nil
	}
	return pool
}

// Cleanup stops maintenance and removes the addresses this process added.
func Cleanup(ctx context.Context, pool *Pool) {
	if pool == nil {
		return
	}
	pool.StopMaintenance()

	pool.mu.Lock()
	added := make(map[string]string, len(pool.addedAddresses))
	for addr, adapter := range pool.addedAddresses {
		added[addr] = adapter
	}
	pool.addedAddresses = make(map[string]string)
	pool.mu.Unlock()

	for addr, adapter := range added {
		_ = removeIPv6Address(addr, adapter)
	}
}
