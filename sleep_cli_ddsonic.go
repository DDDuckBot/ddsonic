package main

// ddsonic: the sleep timer from the command line. "ddsonic sleep MINUTES"
// sets it, "sleep off" cancels it, and the bare "sleep" reads it, through
// the V2 "sleep" operation to the running player, whose Model owns the timer
// (ui/model/sleep_ddsonic.go); --sleep MINUTES starts it with the player.
// Both use the timer Z sets: the same fade, expiry and cancellation, and
// nothing is saved. The operation's "status" name is the bare command's;
// "off" reads the timer first, so that it says whether it cancelled one.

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
		Usage:       fmt.Sprintf("start the sleep timer: fade out and pause after this many minutes (1-%d)", ipc.SleepMaxMinutes),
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
	usage := fmt.Sprintf("usage: %s sleep [MINUTES|off]  (MINUTES: whole minutes, 1 to %d)", appmeta.ClientName(), ipc.SleepMaxMinutes)
	return &cli.Command{
		Name:      "sleep",
		Usage:     "show the sleep timer, set it in minutes, or turn it off",
		ArgsUsage: "[MINUTES|off]",
		Description: fmt.Sprintf("With no argument, shows the time left. MINUTES (1 to %d) starts the\n"+
			"timer, or restarts it from now. When the time is up, playback fades out\n"+
			"and pauses (sleep_fade_seconds, 30 by default; 0 pauses with no fade),\n"+
			"keeping the track and its place. A volume or playback command during\n"+
			"the fade cancels the timer. The timer does not survive a restart.", ipc.SleepMaxMinutes),
		Action: func(ctx context.Context, c *cli.Command) error {
			if c.Args().Len() > 1 {
				return fmt.Errorf("%s", usage)
			}
			if c.Args().Len() == 0 {
				resp, err := ipcSendWithContext(ctx, "sleep", ipc.Request{Name: "status"})
				if err != nil {
					return err
				}
				return printLine(c, sleepLine(resp.Sleep))
			}
			arg := strings.ToLower(strings.TrimSpace(c.Args().First()))
			if arg == "off" {
				return sleepOff(ctx, c)
			}
			n, err := sleepMinutes(arg)
			if err != nil {
				return fmt.Errorf("%s", usage)
			}
			resp, err := ipcSendWithContext(ctx, "sleep", ipc.Request{Name: "start", Value: float64(n)})
			if err != nil {
				return err
			}
			return printLine(c, strings.Replace(sleepLine(resp.Sleep), "Sleep timer:", "Sleep timer set:", 1))
		},
	}
}

// sleepOff cancels the timer if one is set, and says which it did.
func sleepOff(ctx context.Context, c *cli.Command) error {
	resp, err := ipcSendWithContext(ctx, "sleep", ipc.Request{Name: "status"})
	if err != nil {
		return err
	}
	if resp.Sleep == nil || !resp.Sleep.Active {
		return printLine(c, "Sleep timer: off (none was set)")
	}
	if _, err := ipcSendWithContext(ctx, "sleep", ipc.Request{Name: "off"}); err != nil {
		return err
	}
	return printLine(c, "Sleep timer cancelled")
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
