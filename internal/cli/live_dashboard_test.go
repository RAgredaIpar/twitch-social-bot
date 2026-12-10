package cli_test

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RAgredaIpar/twitch-social-bot/internal/cli"
	"github.com/RAgredaIpar/twitch-social-bot/internal/domain"
	"github.com/RAgredaIpar/twitch-social-bot/internal/engine"
	"github.com/RAgredaIpar/twitch-social-bot/internal/i18n"
)

type staticPersonaProvider struct {
	currentID string
	specs     map[string]*domain.PersonaSpec
}

func (p *staticPersonaProvider) Current() *domain.PersonaSpec { return p.specs[p.currentID] }
func (p *staticPersonaProvider) Switch(id string) (*domain.PersonaSpec, error) {
	if s, ok := p.specs[id]; ok {
		p.currentID = id
		return s, nil
	}
	return nil, fmt.Errorf("persona %q not found", id)
}
func (p *staticPersonaProvider) List() []string {
	return []string{"clan_jerarquia", "cohost_amigos", "drama_romance"}
}

func stripANSI(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		if inEsc {
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				inEsc = false
			}
			continue
		}
		if r == '\x1b' {
			inEsc = true
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func TestLogBuffer_RingEvictionAndLines(t *testing.T) {
	lb := cli.NewLogBuffer(3)
	for i := 1; i <= 5; i++ {
		_, _ = fmt.Fprintf(lb, "line %d\n", i)
	}
	got := lb.Lines(10)
	if len(got) != 3 {
		t.Fatalf("expected 3 buffered lines, got %d: %v", len(got), got)
	}
	if got[0] != "line 3" || got[2] != "line 5" {
		t.Fatalf("unexpected ring buffer contents: %v", got)
	}
}

func TestLiveDashboard_StatesLogsToggleAndBoxAlignment(t *testing.T) {
	loc, err := i18n.NewManager("", "es")
	if err != nil {
		t.Fatal(err)
	}
	lb := cli.NewLogBuffer(50)
	_, _ = fmt.Fprintln(lb, "2026/11/24 12:00:00 ¡Suscripción a chat confirmada!")

	var ready atomic.Bool
	ready.Store(true)

	mochi := &domain.PersonaSpec{
		ID:         "cohost_amigos",
		Name:       "Co-Host Amigos",
		BotName:    "Mochi",
		ThemeColor: "#34D399",
	}
	celeste := &domain.PersonaSpec{
		ID:         "drama_romance",
		Name:       "Drama y Romance",
		BotName:    "Celeste",
		ThemeColor: "#F472B6",
	}
	prov := &staticPersonaProvider{
		currentID: "cohost_amigos",
		specs: map[string]*domain.PersonaSpec{
			"cohost_amigos":  mochi,
			"drama_romance":  celeste,
			"clan_jerarquia": {ID: "clan_jerarquia", Name: "Clan y Jerarquía", BotName: "Dante", ThemeColor: "#EF4444"},
		},
	}

	var switchedTo string
	dash := cli.NewLiveDashboard(cli.LiveDashboardConfig{
		Version:       "v2.3.0",
		Broadcaster:   "rhfjfgzrdg",
		HasTwitch:     true,
		Persona:       prov,
		Logs:          lb,
		Locale:        loc,
		EventSubReady: &ready,
		OnPersonaSwitch: func(spec *domain.PersonaSpec) {
			switchedTo = spec.BotName
		},
		StartTime: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
	})

	now := time.Date(2026, 11, 24, 12, 0, 15, 0, time.UTC)

	// 1. IDLE state & verify every box line closes cleanly at same column.
	idleFrame := stripANSI(dash.RenderFrame(now))
	if !strings.Contains(idleFrame, "[  IDLE  ]") || !strings.Contains(idleFrame, "EventSub OK") {
		t.Fatalf("expected IDLE badge and EventSub OK, got:\n%s", idleFrame)
	}
	for _, line := range strings.Split(idleFrame, "\n") {
		if strings.HasPrefix(line, "  │") || strings.HasPrefix(line, "  ╭") || strings.HasPrefix(line, "  ╰") || strings.HasPrefix(line, "  ├") {
			w := len([]rune(line))
			if w != 78 {
				t.Fatalf("expected aligned box width 78, got %d on line %q", w, line)
			}
		}
	}

	// 2. THINKING state.
	dash.ApplyEvent(engine.ActivityEvent{
		Kind:        engine.ActivityThinking,
		Username:    "Rhfjfgzrdg",
		UserMessage: "!bot hola mochi",
		Persona:     mochi,
	})
	thinkFrame := stripANSI(dash.RenderFrame(now))
	if !strings.Contains(thinkFrame, "[ THINK  ]") || !strings.Contains(thinkFrame, "@Rhfjfgzrdg: !bot hola mochi") {
		t.Fatalf("expected THINK state and user message, got:\n%s", thinkFrame)
	}

	// 3. SPEAKING state (ON AIR).
	dash.ApplyEvent(engine.ActivityEvent{
		Kind:        engine.ActivityReplied,
		Username:    "Rhfjfgzrdg",
		UserMessage: "!bot hola mochi",
		BotReply:    "qué onda p, listo para cotorrear",
		Persona:     mochi,
	})
	speakFrame := stripANSI(dash.RenderFrame(now))
	if !strings.Contains(speakFrame, "[ ON AIR ]") || !strings.Contains(speakFrame, "qué onda p, listo para cotorrear") {
		t.Fatalf("expected ON AIR ring and reply text, got:\n%s", speakFrame)
	}

	// 4. Toggle to LOGS view.
	dash.ToggleLogs()
	logsFrame := stripANSI(dash.RenderFrame(now))
	if !strings.Contains(logsFrame, "[LOGS] MODO DEPURACION EN VIVO") || !strings.Contains(logsFrame, "Suscripción a chat confirmada") {
		t.Fatalf("expected live logs frame with buffered log entry, got:\n%s", logsFrame)
	}
	for _, line := range strings.Split(logsFrame, "\n") {
		if strings.HasPrefix(line, "  │") || strings.HasPrefix(line, "  ╭") || strings.HasPrefix(line, "  ╰") {
			w := len([]rune(line))
			if w != 78 {
				t.Fatalf("expected aligned logs box width 78, got %d on line %q", w, line)
			}
		}
	}

	// 5. Open Persona picker ('P'), navigate down from cohost_amigos -> drama_romance, confirm with Enter.
	dash.TogglePersonaPicker()
	if !dash.ShowingPersonaPicker() {
		t.Fatal("expected persona picker active after TogglePersonaPicker")
	}
	pickerFrame := stripANSI(dash.RenderFrame(now))
	if !strings.Contains(pickerFrame, "[PERSONA] CAMBIAR PERSONALIDAD EN VIVO") || !strings.Contains(pickerFrame, "> cohost_amigos") {
		t.Fatalf("expected persona picker highlighting cohost_amigos, got:\n%s", pickerFrame)
	}
	for _, line := range strings.Split(pickerFrame, "\n") {
		if strings.HasPrefix(line, "  │") || strings.HasPrefix(line, "  ╭") || strings.HasPrefix(line, "  ╰") {
			w := len([]rune(line))
			if w != 78 {
				t.Fatalf("expected aligned picker box width 78, got %d on line %q", w, line)
			}
		}
	}

	dash.MovePersonaCursor(1)
	if err := dash.ConfirmPersonaSelection(); err != nil {
		t.Fatalf("unexpected switch error: %v", err)
	}
	if dash.ShowingPersonaPicker() {
		t.Fatal("expected persona picker closed after ConfirmPersonaSelection")
	}
	if switchedTo != "Celeste" || prov.Current().ID != "drama_romance" {
		t.Fatalf("expected switched to Celeste (drama_romance), got %q (%+v)", switchedTo, prov.Current())
	}
	afterSwitchFrame := stripANSI(dash.RenderFrame(now))
	if !strings.Contains(afterSwitchFrame, "Celeste") {
		t.Fatalf("expected live dashboard to show Celeste after switch, got:\n%s", afterSwitchFrame)
	}
}

func TestLiveDashboard_LogsWrapFullMessageAndScroll(t *testing.T) {
	loc, err := i18n.NewManager("", "es")
	if err != nil {
		t.Fatal(err)
	}
	lb := cli.NewLogBuffer(100)
	longErr := "2026/11/24 13:27:52 Error procesando mensaje de chat: llm generate: failed to parse decision: empty LLM response after fallback timeout on deepseek-chat"
	_, _ = fmt.Fprintln(lb, "2026/11/24 13:26:00 OLD_LINE_MARKER_01")
	for i := 2; i <= 18; i++ {
		_, _ = fmt.Fprintf(lb, "2026/11/24 13:26:%02d linea intermedia %d\n", i, i)
	}
	_, _ = fmt.Fprintln(lb, longErr)

	dash := cli.NewLiveDashboard(cli.LiveDashboardConfig{
		Version: "v2.3.2",
		Logs:    lb,
		Locale:  loc,
	})
	dash.ToggleLogs()

	now := time.Date(2026, 11, 24, 13, 28, 0, 0, time.UTC)
	bottomFrame := stripANSI(dash.RenderFrame(now))
	// Full long error text must be visible across wrapped rows (not cut off with …).
	for _, fragment := range []string{
		"Error procesando mensaje de chat:",
		"failed to parse decision: empty LLM response after fallback timeout",
		"deepseek-chat",
		"[Arriba/Abajo] Scroll",
	} {
		if !strings.Contains(bottomFrame, fragment) {
			t.Fatalf("expected wrapped log fragment %q in bottom frame, got:\n%s", fragment, bottomFrame)
		}
	}
	if strings.Contains(bottomFrame, "…") {
		t.Fatalf("expected zero ellipsis truncation in wrapped logs view, got:\n%s", bottomFrame)
	}
	for _, line := range strings.Split(bottomFrame, "\n") {
		if strings.HasPrefix(line, "  │") || strings.HasPrefix(line, "  ╭") || strings.HasPrefix(line, "  ╰") {
			if w := len([]rune(line)); w != 78 {
				t.Fatalf("expected aligned wrapped log box width 78, got %d on line %q", w, line)
			}
		}
	}

	// Scroll up to reveal oldest line and confirm scroll indicator in header.
	dash.ScrollLogs(20)
	scrolledFrame := stripANSI(dash.RenderFrame(now))
	if !strings.Contains(scrolledFrame, "OLD_LINE_MARKER_01") || !strings.Contains(scrolledFrame, "(+") {
		t.Fatalf("expected scrolled logs frame to display oldest line and (+N) indicator, got:\n%s", scrolledFrame)
	}
}
