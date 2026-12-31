package signalbot

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Coach has Claude look at a signal's chart and say, in two or three
// sentences, what is good or bad in it against the owner's own record
// (coach.md in the folder: their red lines, what they do right and the
// mistakes they make) and what they chose on the last signals, in their own
// words. No labels: the words are how it learns what the owner wants.
type Coach struct {
	Claude string // the claude command
	Model  string
	Dir    string // the bot's folder
}

// Reason runs Claude on s and its chart; it may take a minute.
func (c Coach) Reason(ctx context.Context, s Signal, chart string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Claude, "-p", c.prompt(s, chart), "--model", c.Model,
		"--allowedTools", "Read", "--output-format", "json", "--no-session-persistence")
	cmd.Dir = c.Dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("claude: %w", err)
	}
	var r struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	if err := json.Unmarshal(out, &r); err != nil || r.IsError || r.Result == "" {
		return "", fmt.Errorf("claude: %.200s", out)
	}
	return strings.TrimSpace(r.Result), nil
}

func (c Coach) prompt(s Signal, chart string) string {
	side := map[bool]string{false: "Long", true: "Short"}[s.Short]
	var sb strings.Builder
	fmt.Fprintf(&sb, `You are helping a trader review a signal on the %s perpetual 5-minute chart. They are returning after a break and rebuilding market feel: every trade decision is theirs. Write 2-3 concise sentences of context for their reference without deciding for them.

Chart: %s (open with Read). It shows candles up to the signal bar, EMA20 (yellow), VWAP, and the planned entry/stop/target box.
Plan: %s, entry %.2f, stop %.2f, target %.2f (2R). Local time: %s %s (UTC+8).
Rule: after a new trend extreme and pullback to EMA20, enter at the close of the first bar reclaiming trend direction; stop sits beyond the pullback extreme plus one pullback range.
`, s.Symbol, chart, side, s.Entry, s.Stop, s.Target, weekday[s.At.In(beijing).Weekday()], s.At.In(beijing).Format("01-02 15:04"))
	if len(s.Faults) > 0 {
		fmt.Fprintf(&sb, "Backtest \"skip\" flags hit: %s (fallback push since no clean signal appeared today).\n", strings.Join(s.Faults, ", "))
	}
	if len(s.Warnings) > 0 {
		fmt.Fprintf(&sb, "Trading rule warnings right now: %s.\n", strings.Join(s.Warnings, "; "))
	}
	if p, err := os.ReadFile(filepath.Join(c.Dir, "coach.md")); err == nil {
		fmt.Fprintf(&sb, "\nTrader's habits and rules (from their journal):\n---\n%s\n---\n", p)
	}
	if h := history(c.Dir, s.ID, 15); h != "" {
		fmt.Fprintf(&sb, "\nRecent signal choices and notes (primary context for preferences):\n%s\n", h)
	}
	sb.WriteString(`
Requirements: plain English text, under 60 words, no markdown, no bullets, no preamble. Note what looks strong or weak on the chart (structure, location, candle), then whether it touches any rule or common mistake. Do not alter the plan numbers or recommend taking/skipping.`)
	return sb.String()
}

var weekday = [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

// history is the last n signals before id and the owner's notes, a line
// each, oldest first.
func history(dir, id string, n int) string {
	var lines []string
	for _, r := range load(dir, time.Now().AddDate(0, 0, -30)) {
		if r.ID == id || r.Msg == 0 {
			continue
		}
		line := fmt.Sprintf("%s %s: %s", r.At.In(beijing).Format("01-02 15:04"), map[bool]string{false: "Long", true: "Short"}[r.Short],
			map[string]string{"do": "Place order", "skip": "Skip", "wait": "Wait", "expired": "No reply", "": "Pending"}[r.Choice])
		if r.Note != "" {
			line += ", note \"" + r.Note + "\""
		}
		if r.Plan != nil {
			line += "; plan result " + outcome(r.Short, r.Entry, r.Stop, r.At, *r.Plan)
		}
		lines = append(lines, line)
	}
	lines = lines[max(len(lines)-n, 0):]
	if f, err := os.Open(filepath.Join(dir, "log.jsonl")); err == nil {
		defer f.Close()
		var notes []string
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var d Decision
			if json.Unmarshal(sc.Bytes(), &d) == nil && d.Choice == "note" && d.ID == "" && d.Note != "" {
				notes = append(notes, fmt.Sprintf("%s note: \"%s\"", d.At.In(beijing).Format("01-02 15:04"), d.Note))
			}
		}
		lines = append(lines, notes[max(len(notes)-10, 0):]...)
	}
	return strings.Join(lines, "\n")
}
