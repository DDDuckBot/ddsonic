package main

// ddsonic: "ddsonic sleep" and --sleep (sleep_cli_ddsonic.go). The player's
// side, the timer itself, is tested in ui/model (sleep_remote_ddsonic_test.go).

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/ipc"
)

// sleepPlayer is a running player's socket with the TUI's registry and a
// runtime that records each operation it is given and succeeds with result.
type sleepPlayer struct {
	mu     sync.Mutex
	got    []string // "operation params"
	result string
}

func startSleepPlayer(t *testing.T, result string) *sleepPlayer {
	t.Helper()
	saveRetiredConfigDir(t)
	srv, err := ipc.NewServer(ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	p := &sleepPlayer{result: result}
	jobs := srv.JobStore()
	srv.SetV2Dispatcher(ipc.V2DispatcherFunc(func(ctx context.Context, req ipc.V2Request) (ipc.V2Result, *ipc.V2Error) {
		p.mu.Lock()
		p.got = append(p.got, req.Operation+" "+string(req.Params))
		p.mu.Unlock()
		job, err := jobs.CreateWithContext(ctx, req.Operation)
		if err != nil {
			return ipc.V2Result{}, &ipc.V2Error{Code: ipc.V2ErrorCodeInternal, Message: ipc.V2MessageInternal}
		}
		if _, err := jobs.Start(job.ID); err == nil {
			_ = jobs.Succeed(job.ID, json.RawMessage(p.result))
		}
		return ipc.V2Result{Job: &job}, nil
	}))
	srv.SetOperationRegistry(ddsonicOperations())
	return p
}

func (p *sleepPlayer) requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.got)
}

func runSleepCLI(args ...string) (string, error) {
	app := ddsonicApp()
	var out bytes.Buffer
	app.Writer = &out
	err := app.Run(context.Background(), append([]string{"ddsonic"}, args...))
	return out.String(), err
}

func TestSleepCommandSendsTheOperation(t *testing.T) {
	for _, tt := range []struct {
		args   []string
		params string
		result string
		out    string
	}{
		{[]string{"30"}, `{"value":30,"name":"start"}`, `{"ok":true,"sleep":{"active":true,"remaining_seconds":1800}}`, "Sleep timer: 30m left\n"},
		{[]string{"off"}, `{"name":"off"}`, `{"ok":true,"sleep":{"active":false}}`, "Sleep timer: off\n"},
		{[]string{"OFF"}, `{"name":"off"}`, `{"ok":true,"sleep":{"active":false}}`, "Sleep timer: off\n"},
		{[]string{"status"}, `{"name":"status"}`, `{"ok":true,"sleep":{"active":true,"remaining_seconds":61}}`, "Sleep timer: 2m left\n"},
		{nil, `{"name":"status"}`, `{"ok":true,"sleep":{"active":true,"remaining_seconds":12,"fading":true}}`, "Sleep timer: 12s left, fading\n"},
		{[]string{"status"}, `{"name":"status"}`, `{"ok":true,"sleep":{"active":true,"fading":true}}`, "Sleep timer: 0s left, fading\n"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			p := startSleepPlayer(t, tt.result)
			out, err := runSleepCLI(append([]string{"sleep"}, tt.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			if got := p.requests(); !slices.Equal(got, []string{"sleep " + tt.params}) {
				t.Errorf("requests %q, want sleep %s", got, tt.params)
			}
			if out != tt.out {
				t.Errorf("printed %q, want %q", out, tt.out)
			}
		})
	}
}

// A value the player would refuse fails before anything is sent.
func TestSleepCommandRejectsBadValues(t *testing.T) {
	p := startSleepPlayer(t, `{"ok":true}`)
	for _, args := range [][]string{{"0"}, {"-5"}, {"1.5"}, {"1441"}, {"soon"}, {"30m"}, {"30", "extra"}} {
		_, err := runSleepCLI(append([]string{"sleep"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "1 to 1440") {
			t.Errorf("sleep %q: %v, want the usage", args, err)
		}
	}
	if got := p.requests(); len(got) != 0 {
		t.Errorf("sent %q", got)
	}
}

func TestSleepCommandWithoutAPlayer(t *testing.T) {
	saveRetiredConfigDir(t)
	_, err := runSleepCLI("sleep", "30")
	if err == nil || !strings.Contains(err.Error(), "is not running") {
		t.Errorf("err %v, want not running", err)
	}
}

// The TUI's registry advertises sleep, and the socket refuses a non-finite
// value before the runtime sees it.
func TestSleepOperationAdvertised(t *testing.T) {
	op, ok := ddsonicOperations().Lookup("sleep")
	if !ok || !op.Async || !slices.Equal(op.Parameters, []string{"name", "value"}) {
		t.Errorf("sleep operation %#v %v", op, ok)
	}
	p := startSleepPlayer(t, `{"ok":true}`)
	resp, err := ipc.SendV2(ipc.DefaultSocketPath(), ipc.V2Request{ID: json.RawMessage(`"t"`), Method: "operation.submit",
		Operation: "sleep", Params: json.RawMessage(`{"name":"start","value":"30"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if resp.OK || resp.Error == nil || resp.Error.Code != ipc.V2ErrorCodeInvalidParams {
		t.Errorf("answered %+v, want invalid_params", resp)
	}
	if got := p.requests(); len(got) != 0 {
		t.Errorf("runtime saw %q", got)
	}
}

// --sleep is the startup duration in whole minutes, from 1 to 1440.
func TestSleepFlag(t *testing.T) {
	parse := func(args ...string) (config.Overrides, error) {
		app := ddsonicApp()
		var ov config.Overrides
		app.Action = func(_ context.Context, c *cli.Command) error {
			var err error
			ov, err = overridesFromFlags(c)
			return err
		}
		err := app.Run(context.Background(), append([]string{"ddsonic"}, args...))
		return ov, err
	}
	ov, err := parse("--sleep", "45")
	if err != nil || ov.Sleep == nil || *ov.Sleep != 45*time.Minute {
		t.Errorf("--sleep 45: %v %v", ov.Sleep, err)
	}
	ov, err = parse()
	if err != nil || ov.Sleep != nil {
		t.Errorf("no --sleep: %v %v", ov.Sleep, err)
	}
	for _, v := range []string{"0", "-1", "1441", "1.5", "soon"} {
		if _, err := parse("--sleep", v); err == nil {
			t.Errorf("--sleep %s accepted", v)
		}
	}
}
