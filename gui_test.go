package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	. "modernc.org/tk9.0"
	"modernc.org/tk9.0/extensions/eval"

	"romsmith/internal/config"
	"romsmith/internal/i18n"
)

// Run Tk on the main OS thread, in an isolated process with no user files.
func TestMain(m *testing.M) {
	if os.Getenv("APP_GUI_CHILD") == "1" {
		InitializeExtension("eval")
		if err := checkGUI(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestGUI(t *testing.T) {
	if os.Getenv("APP_GUI_TESTS") != "1" {
		t.Skip("set APP_GUI_TESTS=1 in a desktop session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "APP_GUI_CHILD=1")
	cmd.Dir = t.TempDir() // the configuration goes to the working folder
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("GUI regression: %v\n%s", err, output)
	}
	t.Log(string(output))
}

func checkGUI() error {
	defer func() {
		if tcl("info", "commands", ".") != "" { // checkQuit closes it itself
			Destroy(App)
		}
	}()
	// The main window starts hidden on Windows, and a hidden window keeps
	// its size, so the text would never reflow.
	WmDeiconify(App)
	initThemes()
	for _, dark := range []bool{false, true, false} {
		applyTheme(dark)
		if tcl("tk", "windowingsystem") == "aqua" {
			got := tcl("tk::unsupported::MacWindowStyle", "isdark", ".")
			if got != tclBool(dark) {
				return fmt.Errorf("appearance = %s, want dark=%v", got, dark)
			}
		}
		label := TLabel(Txt(strings.Repeat("A long description of conversion options. ", 80)), Wraplength(240), Padding(12))
		Grid(label, Row(0), Column(0), Sticky("we"))
		GridColumnConfigure(App, 0, Weight(1))
		WmMinSize(App, 400, 200)
		wrapToWidth(label)
		settle := func() error {
			_, err := eval.Eval(`unset -nocomplain ::appSettled; after 100 {set ::appSettled 1}; vwait ::appSettled`)
			return err
		}
		if err := settle(); err != nil {
			return err
		}
		if got, _ := strconv.Atoi(tcl("winfo", "reqwidth", ".")); got > 400 {
			return fmt.Errorf("window requests width %d, want at most 400 (dark=%v)", got, dark)
		}
		var heights []string
		for _, width := range []string{"800x600", "400x600", "800x600"} {
			WmGeometry(App, width)
			if err := settle(); err != nil {
				return err
			}
			heights = append(heights, tcl("winfo", "reqheight", label.String()))
		}
		if heights[0] == heights[1] || heights[0] != heights[2] {
			return fmt.Errorf("text did not reflow consistently: %v", heights)
		}
		WmGeometry(App, "")
		if err := settle(); err != nil {
			return err
		}
		if got, _ := strconv.Atoi(tcl("winfo", "reqwidth", ".")); got > 400 {
			return fmt.Errorf("window retained enlarged width request %d", got)
		}
		fmt.Printf("dark=%v: stable width, wide/narrow/wide reflow, appearance OK\n", dark)
		Destroy(label)
	}
	return checkJob()
}

// checkJob runs background jobs in the real window: one that ends, one that
// is cancelled and one that panics. Each must leave the window free again.
func checkJob() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	i18n.Set("en")
	initTooltips()
	u := &ui{cfg: cfg, checked: map[string]bool{}, tabs: newConvTabs()}
	u.build()
	wait := func() error {
		for range 200 {
			if _, err := eval.Eval(`unset -nocomplain ::jobTick; after 10 {set ::jobTick 1}; vwait ::jobTick`); err != nil {
				return err
			}
			if !u.busy {
				return nil
			}
		}
		return fmt.Errorf("the job did not end")
	}
	for _, c := range []struct {
		name string
		work func(ctx context.Context) func(bool)
		log  string
	}{
		{"ends", func(context.Context) func(bool) { return nil }, ""},
		{"cancelled", func(ctx context.Context) func(bool) { <-ctx.Done(); return nil }, "Cancelled"},
		{"panics", func(context.Context) func(bool) { panic("broken file") }, "broken file"},
	} {
		u.logLines = nil
		told, thenBusy := "", false
		u.runJob(func(ctx context.Context) func(bool) {
			c.work(ctx)
			return func(cancelled bool) { told, thenBusy = fmt.Sprint(cancelled), u.busy }
		})
		if !u.busy || tcl(u.cancelBtn.String(), "instate", "disabled") != "0" {
			return fmt.Errorf("%s: window not blocked or Cancel off", c.name)
		}
		if c.name == "cancelled" {
			tcl(u.cancelBtn.String(), "invoke")
		}
		if err := wait(); err != nil {
			return fmt.Errorf("%s: %w", c.name, err)
		}
		want := map[string]string{"ends": "false", "cancelled": "true", "panics": ""}[c.name]
		if told != want || thenBusy {
			return fmt.Errorf("%s: told %q, want %q; busy %v", c.name, told, want, thenBusy)
		}
		if u.cancelMerge != nil || tcl(u.cancelBtn.String(), "instate", "disabled") != "1" {
			return fmt.Errorf("%s: Cancel still on", c.name)
		}
		var log []string
		for _, l := range u.logLines {
			log = append(log, l.String())
		}
		if text := strings.Join(log, "\n"); (c.log == "") != (text == "") || strings.Count(text, c.log) < 1 || len(log) > 1 {
			return fmt.Errorf("%s: log %q", c.name, text)
		}
		fmt.Printf("job %s: OK\n", c.name)
	}
	return checkQuit(u, wait)
}

// checkQuit closes the window while a job runs: "No" leaves both alone,
// "Yes" closes it only after the job has cleaned up.
func checkQuit(u *ui, wait func() error) error {
	evalTcl(`rename ::tk_messageBox ::realMessageBox; proc ::tk_messageBox args {incr ::asked; return $::answer}; set ::asked 0`)
	cleaned, after := false, false
	evalTcl(`set ::gone 0; bind . <Destroy> {if {"%W" eq "."} {set ::gone 1}}`)
	u.runJob(func(ctx context.Context) func(bool) {
		<-ctx.Done()
		time.Sleep(100 * time.Millisecond)
		cleaned = true
		return func(bool) { after = true }
	})
	evalTcl(`set ::answer no`)
	u.quit()
	if tcl("set", "::asked") != "1" || !u.busy || u.closing {
		return fmt.Errorf("answered no: asked %s, busy %v, closing %v", tcl("set", "::asked"), u.busy, u.closing)
	}
	evalTcl(`set ::answer yes`)
	u.quit()
	if tcl("set", "::gone") != "0" || !u.busy {
		return fmt.Errorf("closed before the job stopped")
	}
	if err := wait(); err != nil {
		return err
	}
	closed := tcl("set", "::gone") == "1"
	if !closed || !cleaned || after {
		return fmt.Errorf("answered yes: closed %v, cleaned up %v, went on %v", closed, cleaned, after)
	}
	fmt.Println("quit during a job: OK")
	return nil
}
