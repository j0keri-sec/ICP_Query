package task

import (
	"context"
	"testing"
	"time"
)

func TestCancelStopsTask(t *testing.T) {
	m := NewManager()
	stopped := make(chan struct{})

	m.Go("job", func(ctx context.Context) {
		<-ctx.Done()
		close(stopped)
	})

	m.Cancel("job")

	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("task context was not cancelled")
	}
}

func TestShutdownCancelsAll(t *testing.T) {
	m := NewManager()
	first := make(chan struct{})
	second := make(chan struct{})

	m.Go("first", func(ctx context.Context) {
		<-ctx.Done()
		close(first)
	})
	m.Go("second", func(ctx context.Context) {
		<-ctx.Done()
		close(second)
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m.Shutdown(ctx)

	for name, ch := range map[string]chan struct{}{"first": first, "second": second} {
		select {
		case <-ch:
		default:
			t.Fatalf("%s task was not cancelled by Shutdown", name)
		}
	}
}

func TestReplaceSameName(t *testing.T) {
	m := NewManager()
	firstCancelled := make(chan struct{})
	secondStarted := make(chan struct{})
	secondCancelled := make(chan struct{})

	m.Go("same", func(ctx context.Context) {
		<-ctx.Done()
		close(firstCancelled)
	})
	m.Go("same", func(ctx context.Context) {
		close(secondStarted)
		<-ctx.Done()
		close(secondCancelled)
	})

	select {
	case <-firstCancelled:
	case <-time.After(time.Second):
		t.Fatal("replaced task was not cancelled")
	}
	select {
	case <-secondStarted:
	case <-time.After(time.Second):
		t.Fatal("replacement task did not start")
	}

	m.Cancel("same")
	select {
	case <-secondCancelled:
	case <-time.After(time.Second):
		t.Fatal("replacement task was not cancelled by name")
	}
}

func TestScheduleRestartReplacesAfterDelay(t *testing.T) {
	oldDelay := restartDelay
	oldReplace := replaceProcess
	defer func() {
		restartDelay = oldDelay
		replaceProcess = oldReplace
	}()

	called := make(chan time.Time, 1)
	restartDelay = 30 * time.Millisecond
	replaceProcess = func(exe string, args []string) error {
		if exe == "" {
			t.Error("replacement executable path is empty")
		}
		called <- time.Now()
		return nil
	}

	start := time.Now()
	ScheduleRestart()

	select {
	case <-called:
		t.Fatal("replacement ran before the restart delay elapsed")
	case <-time.After(10 * time.Millisecond):
	}

	select {
	case at := <-called:
		if elapsed := at.Sub(start); elapsed < 25*time.Millisecond {
			t.Fatalf("replacement ran after %v, expected at least the scheduled delay", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("replacement was not invoked after the restart delay")
	}
}
