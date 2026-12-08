package main

// ddsonic: the sleep timer from the command line. "ddsonic sleep MINUTES",
// "sleep off" and "sleep status" (or just "sleep") send the V2 "sleep"
// operation to the running player, whose Model owns the timer
// (ui/model/sleep_ddsonic.go); --sleep MINUTES starts it with the player.
// Both use the timer Z sets: the same fade, expiry and cancellation, and
// nothing is saved.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/ipc"
)

// sleepOperation registers "sleep" on the TUI's registry (ddsonicOperations).
// Its parameters are the protocol's existing "name" and "value".
var sleepOperation = ipc.Operation{
	Name:        "sleep",
	Description: "start, stop or read the sleep timer",
	Async:       true,
	Parameters:  []string{"name", "value"},
}

// sleepFlag is --sleep. A flag holds its parsed value, so each app gets its
// own.
func sleepFlag() *cli.IntFlag {
	return &cli.IntFlag{
		Name:        "sleep",
		Usage:       fmt.Sprintf("start the sleep timer: pause playback after this many minutes (1-%d)", ipc.SleepMaxMinutes),
		HideDefault: true,
		Validator: func(v int) error {
			if _, err := sleepMinutes(strconv.Itoa(v)); err != nil {
				return fmt.Errorf("--sleep %w", err)
			}
			return nil
		},
	}
}

// sleepMinutes parses a sleep duration: whole minutes from 1 to
// ipc.SleepMaxMinutes.
func sleepMinutes(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > ipc.SleepMaxMinutes {
		return 0, fmt.Errorf("takes whole minutes from 1 to %d (got %q)", ipc.SleepMaxMinutes, s)
	}
	return n, nil
}

// sleepOverride is --sleep for config.Overrides; nil when it isn't given.
func sleepOverride(c *cli.Command) *time.Duration {
	if !c.IsSet("sleep") {
		return nil
	}
	d := time.Duration(c.Int("sleep")) * time.Minute
	return &d
}

func sleepCommand() *cli.Command {
	usage := fmt.Sprintf("usage: %s sleep [MINUTES|off|status]  (MINUTES: 1 to %d)", appmeta.ClientName(), ipc.SleepMaxMinutes)
	return &cli.Command{
		Name:      "sleep",
		Usage:     "set, stop or show the sleep timer",
		ArgsUsage: "[MINUTES|off|status]",
		Action: func(ctx context.Context, c *cli.Command) error {
			if c.Args().Len() > 1 {
				return fmt.Errorf("%s", usage)
			}
			req := ipc.Request{Name: "status"}
			switch arg := strings.ToLower(c.Args().First()); arg {
			case "", "status":
			case "off":
				req.Name = "off"
			default:
				n, err := sleepMinutes(arg)
				if err != nil {
					return fmt.Errorf("%s", usage)
				}
				req = ipc.Request{Name: "start", Value: float64(n)}
			}
			resp, err := ipcSendWithContext(ctx, "sleep", req)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(c.Root().Writer, sleepLine(resp.Sleep))
			return err
		},
	}
}

// sleepLine is the timer's state as the command prints it, in the badge's
// units: whole minutes rounded up, and seconds in the last minute.
func sleepLine(s *ipc.SleepInfo) string {
	if s == nil || !s.Active {
		return "Sleep timer: off"
	}
	left := fmt.Sprintf("%ds", s.RemainingSeconds)
	if s.RemainingSeconds >= 60 {
		left = fmt.Sprintf("%dm", (s.RemainingSeconds+59)/60)
	}
	line := "Sleep timer: " + left + " left"
	if s.Fading {
		line += ", fading"
	}
	return line
}
