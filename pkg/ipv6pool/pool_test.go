package ipv6pool

import (
	"context"
	"testing"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/config"
)

func TestNextUnblockedSkipsBlocked(t *testing.T) {
	origLocal := localIPv6Addresses
	origConfigure := configureIPv6Addresses
	t.Cleanup(func() {
		localIPv6Addresses = origLocal
		configureIPv6Addresses = origConfigure
	})

	const (
		first  = "2400:3200:1:2::1"
		second = "2400:3200:1:2::2"
	)
	localIPv6Addresses = func() []string { return []string{first, second} }
	configureIPv6Addresses = func(string, int, string) error {
		t.Fatal("configure should not be called when the pool is already full")
		return nil
	}

	cfg := config.Default()
	cfg.Proxy.LocalIPv6Pool.Enable = true
	cfg.Proxy.LocalIPv6Pool.PoolNum = 2
	cfg.Proxy.LocalIPv6Pool.CheckInterval = 3600
	p := New(config.NewHandle(cfg))
	if !p.Initialize(context.Background()) {
		t.Fatal("Initialize() = false, want true")
	}
	defer p.StopMaintenance()

	blocked := map[string]time.Time{first: time.Now().Add(time.Hour)}
	got, ok := p.NextUnblocked(context.Background(), blocked)
	if !ok {
		t.Fatal("NextUnblocked() ok = false, want true")
	}
	if got != second {
		t.Fatalf("NextUnblocked() = %q, want %q", got, second)
	}
}

func TestRandomAddressEmpty(t *testing.T) {
	p := New(config.NewHandle(config.Default()))
	addr, ok := p.RandomAddress(context.Background())
	if ok {
		t.Fatalf("RandomAddress() = %q, true; want false", addr)
	}
	if addr != "" {
		t.Fatalf("RandomAddress() address = %q, want empty", addr)
	}
}

func TestCleanupRemovesAddedAddresses(t *testing.T) {
	origLocal := localIPv6Addresses
	origConfigure := configureIPv6Addresses
	origRemove := removeIPv6Address
	origSleep := sleep
	t.Cleanup(func() {
		localIPv6Addresses = origLocal
		configureIPv6Addresses = origConfigure
		removeIPv6Address = origRemove
		sleep = origSleep
	})

	const addedAddr = "2400:3200:1:2::2"
	system := []string{"2400:3200:1:2::1"}
	localIPv6Addresses = func() []string { return append([]string(nil), system...) }
	configureIPv6Addresses = func(string, int, string) error {
		system = append(system, addedAddr)
		return nil
	}
	sleep = func(context.Context, time.Duration) bool { return true }
	var removed []string
	removeIPv6Address = func(address, adapter string) error {
		removed = append(removed, address+"@"+adapter)
		return nil
	}

	cfg := config.Default()
	cfg.Proxy.LocalIPv6Pool.Enable = true
	cfg.Proxy.LocalIPv6Pool.PoolNum = 2
	cfg.Proxy.LocalIPv6Pool.CheckInterval = 3600
	cfg.Proxy.LocalIPv6Pool.IPv6NetworkCard = "eth0"
	p := New(config.NewHandle(cfg))
	if !p.Initialize(context.Background()) {
		t.Fatal("Initialize() = false, want true")
	}
	if p.AddressCount() != 2 {
		t.Fatalf("AddressCount() = %d, want 2", p.AddressCount())
	}

	Cleanup(context.Background(), p)
	if len(removed) != 1 || removed[0] != addedAddr+"@eth0" {
		t.Fatalf("removed = %v, want %q", removed, addedAddr+"@eth0")
	}
}

func TestInitializeDoesNotCallConfigureWhenDisabled(t *testing.T) {
	origLocal := localIPv6Addresses
	origConfigure := configureIPv6Addresses
	t.Cleanup(func() {
		localIPv6Addresses = origLocal
		configureIPv6Addresses = origConfigure
	})

	localIPv6Addresses = func() []string { return []string{"2400:3200:1:2::1"} }
	calls := 0
	configureIPv6Addresses = func(string, int, string) error {
		calls++
		return nil
	}

	cfg := config.Default()
	cfg.Proxy.LocalIPv6Pool.Enable = false
	cfg.Proxy.LocalIPv6Pool.PoolNum = 5
	handle := config.NewHandle(cfg)

	p := New(handle)
	if p.Initialize(context.Background()) {
		t.Fatal("Initialize() = true with pool disabled")
	}
	if got := Init(context.Background(), handle); got != nil {
		t.Fatalf("Init() = %v, want nil when disabled", got)
	}
	if calls != 0 {
		t.Fatalf("configure called %d times, want 0", calls)
	}
}
