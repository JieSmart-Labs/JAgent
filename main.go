package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
)

// The window opens 1.5 times the original 720×520, with the sidebar the
// glass rail on the left of the page.
const (
	windowWidth     = 1080
	windowHeight    = 780
	minWindowWidth  = 840
	minWindowHeight = 630
	sidebarWidth    = 232
	// explorerWidth is the right rail browsing the conversation's folder;
	// terminalHeight is where its panel starts above the content's bottom.
	explorerWidth  = 272
	terminalHeight = 250
	// minContentWidth is the narrowest the chat column goes before the
	// right rail gives up room, so the composer's tool row still fits.
	minContentWidth = 420
)

// app is the state the window shows.
type app struct {
	win      *mygo.Window
	doc      *richtext.Document
	composer ui.Handle
	now      time.Time

	// busy, stopping drive the send button while a reply streams; stop
	// cancels the request and stopping lasts until it winds down.
	busy     bool
	stopping bool

	// The conversation the page shows, its scrolling list, and the
	// database it lives in. chatError keeps a storage failure visible.
	chat      *conversation
	chatList  ui.ListState
	chatStore *chatStore
	chatError string
	md        markdown.Options
	// mdTool renders the code blocks of tool calls: the chat's Markdown,
	// in the card's smaller type, with lines wrapped rather than scrolled.
	mdTool  markdown.Options
	mdReady bool
	mdDark  bool

	// stream is the provider request; tests replace it. streamCancel ends
	// the request and streamMsg is the reply it fills. chatEpoch makes a
	// stream from a replaced turn leave the new one alone.
	stream       streamFunc
	streamCancel context.CancelFunc
	streamMsg    *chatMessage
	chatEpoch    int

	// editingKey is the user message the draft will replace; copiedKey
	// and copiedAt flash the copy action's confirmation.
	editingKey int
	copiedKey  int
	copiedAt   time.Time
	clipboard  func(string)

	// planMode amber-tints the send button and shows the Plan Mode badge.
	planMode bool

	// The workspace the tools work in, and what the prompt reads from it:
	// discovered skills and AGENTS.md files. launchRoot is where the app
	// started, the default when no workspace was chosen.
	workspaceRoot string
	launchRoot    string
	homeDir       string
	skills        []skill
	instructions  []instructionFile

	// The MCP servers the config lists and the manager that connects them.
	mcp        *mcpManager
	mcpServers []mcpServerConfig

	// The MCP settings page: which server is open, its transport draft, the
	// multiline fields, and the delete confirmation.
	mcpEditor      int
	mcpConfirm     bool
	mcpTransport   int
	mcpArgsText    string
	mcpEnvText     string
	mcpHeadersText string

	// pendingApprovals holds the channel a waiting tool card answers on,
	// keyed by message, round and stream index. toolAlways is the session's
	// always-allow list; toolApprover lets tests answer instead of the UI.
	pendingApprovals map[string]chan approvalChoice
	toolAlways       map[string]bool
	toolApprover     func(*toolCall, toolSpec) bool

	// attachments are the files the next message carries.
	attachments  []attachment
	nextAttachID int

	permission int
	model      int
	level      int
	// levelValue is the slider's value, which snaps to a level.
	levelValue float64
	// cloudPhase moves the strength slider's canvas, and the effort
	// fields are the reference slider's visual value and jelly.
	cloudPhase  float64
	effortValue float64
	effortPress float32
	effortBody  float32
	effortLean  float32
	effortBoost float32
	// The stop-to-stop tween: from, to, its start time and whether it runs.
	effortFrom     float64
	effortTarget   float64
	effortTweenAt  time.Time
	effortTweening bool
	// effortPressed and effortDragged tell a click on the track from a drag.
	effortPressed   bool
	effortDragged   bool
	effortPressFrom float64
	lastLevelValue  float64
	lastJellyAt     time.Time
	lastFrame       time.Time

	plusOpen       bool
	permissionOpen bool
	modelOpen      bool
	contextOpen    bool
	settingsOpen   bool

	// appearance is the theme segment chosen, light or dark; settingsFile
	// is where the preferences between launches live.
	appearance   int
	settingsFile string

	// The provider configuration at ~/.jagent/config.json: what is loaded,
	// where it goes, and the place the settings dialog's model section is
	// at (the list, a provider, its fetched catalog, or one of its models).
	configFile     string
	configError    string
	providers      []providerConfig
	configProvider int
	configModel    int
	configFetched  int
	configCatalog  []catalogModel
	configProtocol string
	configReveal   bool
	configConfirm  bool

	// The model editor's drafts, which hold text that may not parse yet.
	configContext string
	configOutput  string
	configEfforts string

	// configNotes reports the outcome of a fetch or a test, keyed by the
	// task that wrote it; configRunning keeps a task from starting twice.
	configNotes   map[string]providerNote
	configRunning map[string]bool

	// section is the selected sidebar entry, and settingsTab the settings
	// section the dialog shows.
	section     int
	settingsTab int
	// sidebarCollapsed hides the rail; the page takes its room.
	sidebarCollapsed bool

	// The right rail browses the conversation's folder: which directories
	// are open and what each one listed, kept until a refresh.
	explorerOpen     bool
	explorerExpanded map[string]bool
	explorerDirs     map[string]explorerListing
	explorerScroll   ui.ScrollState

	// The terminal runs in the conversation's folder. It starts on first
	// show, keeps running while the panel is closed, and restarts when the
	// folder changes.
	term       *terminal.Terminal
	termOpen   bool
	termErr    string
	termExited bool
	termHeight float32
	termHandle ui.Handle
	termFocus  bool

	// The project page groups the stored threads by folder.
	projects      []projectGroup
	projectsOpen  map[string]bool
	projectsDirty bool

	completion completion

	files []string

	autoFocused     bool
	composerFocused bool
	// focusComposer asks for the composer's focus on the next frame, after
	// the click that sent a message has passed.
	focusComposer bool
}

func newApp() *app {
	a := &app{
		doc:              richtext.NewDocument(richtext.NewText("")),
		level:            1,
		levelValue:       1,
		effortValue:      1,
		effortFrom:       1,
		effortTarget:     1,
		effortPress:      1,
		effortBoost:      1,
		appearance:       appearanceDark,
		configProvider:   -1,
		configModel:      -1,
		configFetched:    -1,
		configNotes:      map[string]providerNote{},
		configRunning:    map[string]bool{},
		chat:             newConversation(),
		stream:           streamProvider,
		clipboard:        mygo.Clipboard.WriteText,
		pendingApprovals: map[string]chan approvalChoice{},
		toolAlways:       map[string]bool{},
		mcpEditor:        -1,
		explorerExpanded: map[string]bool{},
		explorerDirs:     map[string]explorerListing{},
		projectsOpen:     map[string]bool{},
		termHeight:       terminalHeight,
	}
	if wd, err := os.Getwd(); err == nil {
		a.launchRoot = wd
		a.workspaceRoot = wd
		a.files = loadWorkspaceFiles(wd)
	}
	if home, err := os.UserHomeDir(); err == nil {
		a.homeDir = home
	}
	a.loadSkills()
	a.loadInstructions()
	a.mcp = newMCPManager(a.workspaceRoot, a.mcpChanged)
	return a
}

// mcpChanged asks for a redraw after a server's state or tool list changed.
func (a *app) mcpChanged() {
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (a *app) view(c *ui.Context) {
	applyBrandTheme(c)
	a.now = c.Now()
	a.advanceClouds(a.now)
	a.syncLevel()
	a.scanCompletion()
	if a.focusComposer {
		a.composer.Focus(c)
		a.focusComposer = false
	}
	if a.termFocus && a.termOpen {
		a.termHandle.Focus(c)
		a.termFocus = false
	}
	if a.section == 1 && a.projectsDirty {
		a.loadProjects()
	}

	// The scene is what the glass shows through, bent and frosted along
	// its bezel.
	pal := scenePalette(c.Theme())
	w, h := c.Size()
	page := ui.Box(c).Fill()
	target := float32(0)
	if !a.sidebarCollapsed {
		target = 1
	}
	shown := page.Animate("sidebar", target, 250*time.Millisecond)
	sideW := sidebarWidth * shown
	rightTarget := float32(0)
	if a.explorerOpen {
		rightTarget = 1
	}
	rightShown := page.Animate("explorer", rightTarget, 250*time.Millisecond)
	// The rail keeps the composer usable: on a narrow window it gives way
	// down to the width the room allows.
	panelW := float32(explorerWidth)
	if room := w - sideW - 48 - minContentWidth; room < panelW {
		panelW = max(0, room)
	}
	rightW := panelW * rightShown
	page.Children(func() {
		pageScene(c, page, w, h, pal)

		// The wordmark is the empty chat's placeholder; a conversation,
		// the project page or the skills page takes its place.
		showWordmark := a.section == 0 && len(a.chat.Messages) == 0
		if showWordmark {
			ui.Box(c).Absolute().Left(sideW).Top(0).Right(rightW).Bottom(0).Center().Children(func() {
				ui.Text(c, "JAgent").FontSize(textDisplay).Bold().TextColor(pal.wordmark)
			})
		}

		// The rail runs to the top of the window, under the window controls.
		// It clips and fades as it withdraws, so its rows keep their width
		// instead of reflowing on the way.
		if shown > 0 {
			ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(sideW).Clip().Opacity(shown).Children(func() {
				a.sidebar(c)
			})
		}

		// The rest of the title bar drags the window where the rail does
		// not cover it.
		bar := c.TitleBar()
		ui.Box(c).Absolute().Left(sideW).Top(0).Right(0).Height(titleBand(bar)).DragWindow()

		// The toggle sits right of the window controls and stays when the
		// rail is away.
		a.sidebarToggle(c)

		// The right rail mirrors it and slides in from the edge, browsing
		// the conversation's folder.
		if rightShown > 0 {
			ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(rightW).Clip().Opacity(rightShown).Children(func() {
				rail := ui.Column(c).Absolute().Right(0).Top(0).Bottom(0).Width(panelW).
					Padding(titleBand(bar)+10, 12, 12, 12).Gap(2).DragWindow()
				frost(rail, c.Theme(), 30, func() {
					a.explorer(c)
				})
			})
		}

		// The conversation and the composer share one column; the list
		// grows above the card, and the card is still built after the
		// list so its glass samples what is behind it. The terminal, when
		// open, is the bottom pane below the composer.
		var card, plus, permission, model, context ui.Element
		ui.Box(c).Absolute().Left(sideW + 24).Right(24 + rightW).Top(titleBand(bar)).Bottom(20).Children(func() {
			content := func() {
				ui.Column(c).FillWidth().FillHeight().Children(func() {
					if a.section == 0 {
						if a.chatError != "" {
							a.chatErrorBanner(c)
						}
						a.chatView(c)
					} else if a.section == 1 {
						a.projectsView(c)
					} else if a.section == 2 {
						a.skillsView(c)
					} else {
						ui.Spacer(c).Grow(1)
					}
					ui.Row(c).FillWidth().Justify(ui.Center).MarginTop(14).Children(func() {
						card, plus, permission, model, context = a.composerView(c)
					})
				})
			}
			if a.termOpen {
				ui.SplitVertical(c, &a.termHeight, content, func() { a.terminalPanel(c) }).
					SplitSecond().SplitGap(12).
					SplitLimits(ui.SplitLimits{FirstMin: 220, SecondMin: 140}).
					SplitReset(terminalHeight).Fill()
			} else {
				content()
			}
		})
		a.topRightIcons(c)
		a.overlays(c, card, plus, permission, model, context)
	})
}

func main() {
	setupLogging()
	log.Printf("app: starting %s", mygo.App.Name())
	a := newApp()
	a.loadConfig()
	a.loadSettings()
	a.loadChat()
	mygo.App.OnQuit(func() {
		log.Printf("app: quitting")
		a.closeChat()
		a.closeTerminal()
		if a.mcp != nil {
			a.mcp.close()
		}
	})
	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:     "JAgent",
			Width:     windowWidth,
			Height:    windowHeight,
			MinWidth:  minWindowWidth,
			MinHeight: minWindowHeight,
			// The window controls sit over the sidebar, inside the app.
			TitleBarStyle: mygo.TitleBarHidden,
			// Opens where the user left it last time. The key changed with
			// the larger frame, so old 720×520 state does not shrink it.
			StateKey: "main-v2",
			// The window shows the interface MyGo draws, not a web page.
			Content: ui.View(a.view),
		})
		a.win = w
		log.Printf("app: window ready %dx%d", windowWidth, windowHeight)
		// MCP servers connect in the background; the composer works
		// without them.
		if a.mcp != nil {
			a.mcp.start(a.mcpServers)
		}
		// Files dropped on the window join the next message, as a drop on
		// the reference composer does.
		w.OnFileDrop(func(e *mygo.FileDropEvent) {
			w.Update(func() { a.addAttachmentPaths(e.Paths) })
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatalf("app: run: %v", err)
	}
}
