package action

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/micro-editor/micro/v2/internal/buffer"
	"github.com/micro-editor/micro/v2/internal/util"
	"github.com/micro-editor/tcell/v2"
)

// FileManagerPane is a pane that lists the contents of a directory and lets
// the user navigate and manage files with the keyboard.
type FileManagerPane struct {
	*BufPane

	previewBuf *BufPane

	entries []os.DirEntry // its contents
	cursor  int           // index of the selected entry
	offset  int           // index of the first visible entry
	filter  string        // items filter
	dot     bool          // show dotfiles

	started bool
}

// NewFileManager creates a file manager that lists util.WorkDir
func NewFileManagerPaneFromBuf(b *buffer.Buffer, t *Tab) *FileManagerPane {
	e := NewBufPaneFromBuf(b, t)
	e.SetID(t.ID())

	fm := &FileManagerPane{BufPane: e}
	t.Panes = append(t.Panes, fm)
	return fm
}

func (fm *FileManagerPane) Toggle() {
	if fm.started {
		fm.Quit()
	} else {
		if err := fm.Start(); err != nil {
			InfoBar.Error(err)
			return
		}
	}
}

func (fm *FileManagerPane) Start() error {
	if err := fm.readDir(util.WorkDir); err != nil {
		return err
	}

	Tabs.AddTab(fm.Tab())
	Tabs.SetActive(len(Tabs.List) - 1)
	Tabs.SetDisplay(false)

	fm.started = true
	fm.Display()
	return nil
}

func (fm *FileManagerPane) Started() bool {
	return fm.started
}

// Quit closes the pane
func (fm *FileManagerPane) Quit() {
	fm.started = false
	Tabs.SetActive(tabIndex(PrevTab()))
	Tabs.RemoveTab(fm.ID())
	Tabs.SetDisplay(true)
}

// QuitWithCmd Quit's and then executes a given command
func (fm *FileManagerPane) QuitWithCmd(cmd func([]string), args []string) {
	fm.Quit()
	cmd(args)
}

// readDir lists path and makes it the current directory.
func (fm *FileManagerPane) readDir(path string) error {
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}

	trim := strings.TrimSpace(fm.filter)

	if trim != "" {
		re, err := regexp.Compile(trim)
		if err != nil {
			return err
		}

		filtered := make([]os.DirEntry, 0, len(entries))
		for _, entry := range entries {
			if re.MatchString(entry.Name()) {
				filtered = append(filtered, entry)
			}
		}
		entries = filtered
	}

	if !fm.dot {
		filtered := make([]os.DirEntry, 0, len(entries))
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			filtered = append(filtered, entry)
		}
		entries = filtered
	}

	fm.entries = entries
	fm.cursor, fm.offset = 0, 0

	fm.CdCmd([]string{path})
	return nil
}

// Refresh re-reads the current directory, keeping the selection if possible.
func (fm *FileManagerPane) Refresh() {
	name := fm.selectedName()
	if err := fm.readDir(util.WorkDir); err != nil {
		InfoBar.Error(err)
		return
	}
	fm.selectName(name)
}

// selected returns the selected entry, or nil if the directory is empty.
func (fm *FileManagerPane) selected() os.DirEntry {
	if fm.cursor < 0 || fm.cursor >= len(fm.entries) {
		return nil
	}
	return fm.entries[fm.cursor]
}

func (fm *FileManagerPane) selectedName() string {
	if e := fm.selected(); e != nil {
		return e.Name()
	}
	return ""
}

// selectName moves the cursor to the entry with the given name, if present.
func (fm *FileManagerPane) selectName(name string) {
	for i, e := range fm.entries {
		if e.Name() == name {
			fm.cursor = i
			return
		}
	}
}

func (fm *FileManagerPane) move(delta int) {
	if len(fm.entries) == 0 {
		return
	}
	fm.cursor = util.Min(util.Max(fm.cursor+delta, 0), len(fm.entries)-1)
}

// enter descends into the selected directory.
func (fm *FileManagerPane) enter() {
	e := fm.selected()
	if e == nil || !e.IsDir() {
		return
	}
	if err := fm.readDir(filepath.Join(util.WorkDir, e.Name())); err != nil {
		InfoBar.Error(err)
	}
}

// up goes to the parent directory and selects the directory we came from.
func (fm *FileManagerPane) up() {
	from := filepath.Base(util.WorkDir)
	if err := fm.readDir(filepath.Dir(util.WorkDir)); err != nil {
		InfoBar.Error(err)
		return
	}
	fm.selectName(from)
}

// split opens the selected file in a vertical split.
func (fm *FileManagerPane) split() {
	e := fm.selected()
	if e == nil || e.IsDir() {
		return
	}
	buf, err := buffer.NewBufferFromFile(e.Name(), buffer.BTDefault)
	if err != nil {
		InfoBar.Error(err)
		return
	}

	if fm.previewBuf != nil {
		for _, p := range fm.tab.Panes {
			if p == fm.previewBuf {
				fm.previewBuf.OpenBuffer(buf)
				return
			}
		}
	}

	fm.previewBuf = fm.VSplitIndex(buf, true)
}

func tabIndex(t *Tab) int {
	for i, tab := range Tabs.List {
		if tab == t {
			return i
		}
	}
	return -1
}

func (fm *FileManagerPane) open() {
	e := fm.selected()
	if e == nil || e.IsDir() {
		return
	}

	h := PrevTab().CurPane()
	if h == nil {
		fm.newTabOpen()
		return
	}

	open := func() {
		b, err := buffer.NewBufferFromFile(e.Name(), buffer.BTDefault)
		if err != nil {
			InfoBar.Error(err)
			return
		}
		fm.Quit()
		Tabs.SetActive(tabIndex(PrevTab()))
		h.OpenBuffer(b)
	}

	if h.Buf.Modified() && !h.Buf.Shared() {
		h.closePrompt("Save", open)
	} else {
		open()
	}
}

// newTabOpen opens the selected file in a new tab and exits.
func (fm *FileManagerPane) newTabOpen() {
	e := fm.selected()
	if e == nil || e.IsDir() {
		return
	}
	fm.QuitWithCmd(fm.NewTabCmd, []string{e.Name()})
}

func (fm *FileManagerPane) toggleDot() {
	fm.dot = !fm.dot
	fm.Refresh()
}

func (fm *FileManagerPane) promptDelete() {
	e := fm.selected()
	if e == nil {
		return
	}

	kind := "file"
	if e.IsDir() {
		kind = "directory"
	}
	prompt := fmt.Sprintf("Are you sure you want to delete the current %s? (y,n,esc)", kind)

	InfoBar.YNPrompt(prompt, func(ok bool, cancel bool) {
		if !ok || cancel {
			return
		}
		fm.RmCmd([]string{e.Name()})
		fm.Refresh()
	})
}

func (fm *FileManagerPane) promptRename() {
	e := fm.selected()
	if e == nil {
		return
	}
	old := e.Name()

	InfoBar.Prompt("Enter a new name:", "", "", nil, func(name string, cancel bool) {
		if cancel || name == "" {
			return
		}
		fm.RenameCmd([]string{old, name})
		fm.Refresh()
		fm.selectName(name)
	})
}

func (fm *FileManagerPane) promptCreate(what string, create func([]string)) {
	InfoBar.Prompt("Enter "+what+" name:", "", "", nil, func(name string, cancel bool) {
		if cancel || name == "" {
			return
		}
		create([]string{name})
		fm.Refresh()
		fm.selectName(name)
	})
}

func (fm *FileManagerPane) promptFind() {
	InfoBar.Prompt("Find (regex): ", "", "", nil, func(regex string, cancel bool) {
		if cancel || regex == "" {
			return
		}
		fm.filter = regex
		fm.Refresh()
	})
}

func (fm *FileManagerPane) HandleEvent(e tcell.Event) {
	switch e := e.(type) {
	case *tcell.EventKey:
		switch e.Key() {
		case tcell.KeyCtrlQ:
			fm.Quit()
			return
		case tcell.KeyEscape:
			if strings.TrimSpace(fm.filter) != "" {
				fm.filter = ""
				fm.Refresh()
			}
			return
		case tcell.KeyUp:
			fm.move(-1)
		case tcell.KeyDown:
			fm.move(1)
		case tcell.KeyCtrlR:
			fm.Refresh()
		case tcell.KeyCtrlF:
			fm.promptFind()
			return
		case tcell.KeyRune:
			switch e.Rune() {
			// Show bindings
			case 'k':
				fm.move(-1)
			case 'j':
				fm.move(1)
			case 'l':
				if e := fm.selected(); e != nil && e.IsDir() {
					fm.enter()
				} else {
					fm.split()
				}
			case 'o':
				fm.open()
			case 'h':
				fm.up()
			case 't':
				fm.newTabOpen()
			case 'd':
				fm.promptDelete()
			case 'r':
				fm.promptRename()
			case 'n':
				fm.promptCreate("file", fm.TouchCmd)
			case 'N':
				fm.promptCreate("directory", fm.MkdirCmd)
			case 'i':
				fm.toggleDot()
			}
		}
	}
	fm.BufPane.HandleEvent(e)
}

// Display renders the listing into the buffer and places the cursor line.
func (fm *FileManagerPane) Display() {
	height := fm.GetView().Height
	if height <= 1 {
		return
	}
	visible := height - 1 // the first line holds the directory

	// Keep the cursor inside the visible window.
	if fm.cursor < fm.offset {
		fm.offset = fm.cursor
	} else if fm.cursor >= fm.offset+visible {
		fm.offset = fm.cursor - visible + 1
	}
	fm.offset = util.Max(fm.offset, 0)

	var sb strings.Builder
	sb.WriteString(" " + util.WorkDir)

	end := util.Min(fm.offset+visible, len(fm.entries))
	visibleEntries := fm.entries[fm.offset:end]
	for _, e := range visibleEntries {
		sb.WriteString("\n")
		sb.WriteString(" " + e.Name())
		if e.IsDir() {
			sb.WriteString("/")
		}
	}
	if len(visibleEntries) == 0 {
		sb.WriteString("\n No files found")
	}

	eh := fm.Buf.EventHandler
	eh.Remove(fm.Buf.Start(), fm.Buf.End())
	eh.Insert(buffer.Loc{X: 0, Y: 0}, sb.String())

	fm.Cursor.X = 0
	fm.Cursor.Y = 0
	if len(fm.entries) > 0 {
		fm.Cursor.Y = fm.cursor - fm.offset + 1
	}
	fm.StartOfText()
	fm.BufPane.Display()
	eh.UndoStack = &buffer.TEStack{}
	eh.RedoStack = &buffer.TEStack{}
}
