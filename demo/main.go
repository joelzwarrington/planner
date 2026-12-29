// Command demo records demo/website.gif. Run it with: task demo:website
//
// It runs its own server, with a new database and account. Chrome has a virtual
// authenticator, which uses passkeys without asking anyone.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/webauthn"
	"github.com/chromedp/chromedp"

	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/server"
)

const (
	width, height = 1000, 860 // of the window, which has a toolbar
	scale         = 2
	fps           = 12
	timeout       = time.Minute
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() (err error) {
	output, err := filepath.Abs(filepath.Join("demo", "website.gif"))
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "planner-demo-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	url, stop, err := serve(ctx, filepath.Join(dir, "demo.db"))
	if err != nil {
		return err
	}
	defer stop()

	// Recordings ignore an emulated viewport, so the window itself has the size.
	ctx, cancel = chromedp.NewContext(ctx, chromedp.WithAllocatorOptions(
		chromedp.WindowSize(width, height),
		chromedp.Flag("force-device-scale-factor", strconv.Itoa(scale)),
	))
	defer cancel()
	b := &browser{ctx: ctx, url: url}
	if err := b.start(); err != nil {
		return fmt.Errorf("starting Chrome: %w", err)
	}
	if err := b.signUp(); err != nil {
		return fmt.Errorf("signing up: %w", err)
	}
	if err := b.syncExamples(dir); err != nil {
		return fmt.Errorf("syncing the examples: %w", err)
	}
	if err := b.open(planner.DefaultSpace); err != nil {
		return fmt.Errorf("opening the space: %w", err)
	}
	frames, err := b.record(b.tour)
	if err != nil {
		return fmt.Errorf("recording: %w", err)
	}
	return writeGIF(frames, dir, output)
}

// serve runs a server on any free port, and returns its address.
func serve(ctx context.Context, database string) (url string, stop func(), err error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	url = fmt.Sprintf("http://localhost:%d", l.Addr().(*net.TCPAddr).Port)
	store, err := db.Open(ctx, database)
	if err != nil {
		l.Close()
		return "", nil, err
	}
	s, err := server.New(store, server.Config{
		URL:      url,
		MaxUsers: 1,
		Logger:   slog.New(slog.DiscardHandler),
	})
	if err != nil {
		store.Close()
		l.Close()
		return "", nil, err
	}
	hs := &http.Server{Handler: s}
	go hs.Serve(l)
	return url, func() {
		hs.Close()
		store.Close()
	}, nil
}

type browser struct {
	ctx  context.Context
	url  string // of the server
	x, y float64
}

// Selectors by what the user sees.
func button(name string) string { return fmt.Sprintf("//button[normalize-space()=%q]", name) }
func link(name string) string   { return fmt.Sprintf("//main//a[normalize-space()=%q]", name) }
func field(name string) string  { return fmt.Sprintf("//input[@name=%q]", name) }

// list is what a space has on its page.
const list = `//*[@id="items"]`

func (b *browser) start() error {
	light := emulation.SetEmulatedMediaParams{Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: "light"}}}
	if _, err := chromedp.Call(b.ctx, emulation.SetEmulatedMedia, light); err != nil {
		return err
	}
	if _, err := chromedp.Call(b.ctx, webauthn.Enable, webauthn.EnableParams{}); err != nil {
		return err
	}
	if _, err := chromedp.Call(b.ctx, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{Source: showPointer}); err != nil {
		return err
	}
	_, err := chromedp.Call(b.ctx, webauthn.AddVirtualAuthenticator, webauthn.AddVirtualAuthenticatorParams{
		Options: &webauthn.VirtualAuthenticatorOptions{
			Protocol:                    "ctap2",
			Transport:                   "internal",
			HasResidentKey:              true,
			HasUserVerification:         true,
			IsUserVerified:              true,
			AutomaticPresenceSimulation: true,
		},
	})
	return err
}

func (b *browser) signUp() error {
	return chromedp.Do(b.ctx,
		chromedp.Navigate(b.url+"/register"),
		chromedp.SendKeys(field("name"), "Sam"),
		chromedp.Click(button("Sign up with a passkey")),
		chromedp.Click(link("I've saved them")),
		chromedp.WaitVisible(list), // of the only space
	)
}

// syncExamples adds planner's example tasks and events to the account, as a
// computer that the user approves.
func (b *browser) syncExamples(dir string) error {
	// These keep planner away from the files and logins of whoever runs this, and
	// from opening their browser.
	for name, value := range map[string]string{
		"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, "config"), "BROWSER": "true",
	} {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	for _, name := range []string{planner.TasksFile, planner.EventsFile} {
		if _, err := planner.InitFile(name, true); err != nil {
			return err
		}
	}
	var approveErr error
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	_, err := planner.Login(ctx, b.url, func(_, url string) {
		approveErr = chromedp.Do(b.ctx, chromedp.Navigate(url), chromedp.Click(button("Authorize")))
		if approveErr != nil {
			cancel()
		}
	})
	if err != nil {
		return errors.Join(approveErr, err)
	}
	client, address, err := planner.Connect("")
	if err != nil {
		return err
	}
	if _, _, err := planner.LinkSpace(b.ctx, client, address, planner.DefaultSpace, false); err != nil {
		return err
	}
	_, _, err = planner.Sync(b.ctx, false)
	return err
}

// open shows the list of a space.
func (b *browser) open(space string) error {
	return chromedp.Do(b.ctx,
		chromedp.Navigate(b.url),
		chromedp.Click(link(space)),
		chromedp.WaitVisible(list),
	)
}

// tour is what the recording shows.
func (b *browser) tour() error {
	return chromedp.Do(b.ctx,
		chromedp.Sleep(1500*time.Millisecond),
		b.click(`//form[contains(@class, "tasks")]//input[@name="text"]`),
		typeText("Buy a birthday present +Family"),
		b.click(field("priority")),
		typeText("A"),
		b.click(button("Add task")),
		chromedp.WaitVisible(`//li[contains(., "Buy a birthday present")]`),
		chromedp.Sleep(1500*time.Millisecond),
		b.click(`//button[starts-with(@aria-label, "Mark as done: Review the roadmap")]`),
		chromedp.Sleep(2*time.Second),
	)
}

// click moves the pointer to an element, and clicks it.
func (b *browser) click(sel string) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		if err := chromedp.Do(ctx, chromedp.WaitVisible(sel), chromedp.Sleep(500*time.Millisecond), chromedp.ScrollIntoView(sel)); err != nil {
			return err
		}
		box, err := chromedp.Run(ctx, chromedp.Dimensions(sel))
		if err != nil {
			return err
		}
		// The border has the x and y of each corner, clockwise from the top left.
		x, y := (box.Border[0]+box.Border[4])/2, (box.Border[1]+box.Border[5])/2
		const steps = 15
		fromX, fromY := b.x, b.y
		for i := 1.0; i <= steps; i++ {
			b.x, b.y = fromX+(x-fromX)*i/steps, fromY+(y-fromY)*i/steps
			if err := chromedp.Do(ctx, chromedp.MouseEvent(input.DispatchMouseEventTypeMouseMoved, b.x, b.y), chromedp.Sleep(20*time.Millisecond)); err != nil {
				return err
			}
		}
		return chromedp.Do(ctx, chromedp.Sleep(300*time.Millisecond), chromedp.MouseClickXY(x, y))
	})
}

// typeText types into the element that has the focus.
func typeText(text string) chromedp.Action[chromedp.Void] {
	var steps []chromedp.Action[chromedp.Void]
	for _, r := range text {
		steps = append(steps, chromedp.KeyEvent(string(r)), chromedp.Sleep(50*time.Millisecond))
	}
	return chromedp.Steps(steps...)
}

// showPointer draws the pointer, which recordings don't have. It stays where it
// is when another page loads.
const showPointer = `addEventListener("DOMContentLoaded", () => {
	const dot = document.createElement("div");
	Object.assign(dot.style, {
		position: "fixed", zIndex: 9999, width: "18px", height: "18px", margin: "-9px 0 0 -9px",
		borderRadius: "50%", background: "rgb(90 63 192 / 45%)", pointerEvents: "none",
	});
	const move = ([x, y]) => Object.assign(dot.style, { left: x + "px", top: y + "px" });
	move(JSON.parse(sessionStorage.getItem("pointer") ?? "[-50,-50]"));
	addEventListener("mousemove", (e) => {
		move([e.clientX, e.clientY]);
		sessionStorage.setItem("pointer", JSON.stringify([e.clientX, e.clientY]));
	});
	document.body.append(dot);
})`

// frame is what the page looked like from a time until the next frame.
type frame struct {
	png  []byte
	time time.Time
}

// record returns the frames of the page while f runs. Chrome sends one each time
// that the page changes. Taking screenshots instead can hang while a page loads.
func (b *browser) record(f func() error) ([]frame, error) {
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	events := chromedp.Events(ctx, page.ScreencastFrame)
	var frames []frame
	done := make(chan struct{})
	go func() {
		defer close(done)
		for e, err := range events {
			if err != nil {
				return // it was canceled
			}
			frames = append(frames, frame{e.Data, time.Now()})
			chromedp.Call(ctx, page.ScreencastFrameAck, page.ScreencastFrameAckParams{SessionID: e.SessionID})
		}
	}()
	_, err := chromedp.Call(ctx, page.StartScreencast, page.StartScreencastParams{Format: "png"})
	if err == nil {
		err = f()
	}
	cancel()
	<-done
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, errors.New("Chrome sent no frames")
	}
	return append(frames, frame{time: time.Now()}), nil
}

// writeGIF turns frames into a GIF. The last one only says when it ends.
func writeGIF(frames []frame, dir, output string) error {
	var list strings.Builder
	var name string
	for i, f := range frames[:len(frames)-1] {
		name = fmt.Sprintf("%d.png", i)
		if err := os.WriteFile(filepath.Join(dir, name), f.png, 0o600); err != nil {
			return err
		}
		fmt.Fprintf(&list, "file %s\nduration %f\n", name, frames[i+1].time.Sub(f.time).Seconds())
	}
	fmt.Fprintf(&list, "file %s\n", name) // or ffmpeg ignores the last duration
	listFile := filepath.Join(dir, "frames.txt")
	if err := os.WriteFile(listFile, []byte(list.String()), 0o600); err != nil {
		return err
	}
	cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "concat", "-i", listFile,
		"-vf", fmt.Sprintf("fps=%d,", fps)+"split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=none:diff_mode=rectangle",
		output)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
