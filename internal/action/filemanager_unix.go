package action

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"os/user"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/dustin/go-humanize"
	"github.com/micro-editor/micro/v2/internal/buffer"
	"github.com/micro-editor/micro/v2/internal/util"
	"github.com/micro-editor/tcell/v2"
	"golang.org/x/sys/unix"
)

type File struct {
	info os.FileInfo
	stat unix.Stat_t
}

// FileManagerPane is a pane that lists the contents of a directory and lets
// the user navigate and manage files with the keyboard.
type FileManagerPane struct {
	*BufPane

	previewBuf *BufPane

	files    []File         // its contents
	cursor   int            // index of the selected entry
	offset   int            // index of the first visible entry
	filter   string         // files filter
	dotFiles bool           // show dotfiles
	cursors  map[string]int // map of previously opened paths

	started bool
}

// NewFileManager creates a file manager that lists util.WorkDir
func NewFileManagerPaneFromBuf(b *buffer.Buffer, t *Tab) *FileManagerPane {
	e := NewBufPaneFromBuf(b, t)
	e.SetID(t.ID())

	fm := &FileManagerPane{
		BufPane: e,
		cursors: make(map[string]int),
	}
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
	Tabs.SetActive(TabIndex(PrevTab()))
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
	dirEntries, err := os.ReadDir(path)
	if err != nil {
		return err
	}

	trim := strings.TrimSpace(fm.filter)
	re, err := regexp.Compile(trim)
	if err != nil {
		return err
	}

	fm.cursors[util.WorkDir] = fm.cursor
	fm.CdCmd([]string{path})

	var files []File
	for _, e := range dirEntries {
		if trim != "" && !re.MatchString(e.Name()) {
			continue
		}
		if !fm.dotFiles && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		var stat unix.Stat_t
		if err := unix.Lstat(e.Name(), &stat); err != nil {
			continue
		}
		info, err := os.Lstat(e.Name())
		if err != nil {
			continue
		}

		files = append(files, File{
			stat: stat,
			info: info,
		})
	}

	fm.files = files
	fm.cursor, fm.offset = fm.cursors[path], 0

	return nil
}

// Refresh re-reads the current directory, keeping the selection if possible.
func (fm *FileManagerPane) Refresh() {
	if err := fm.readDir(util.WorkDir); err != nil {
		InfoBar.Error(err)
		return
	}
}

// selected returns the selected entry, or nil if the directory is empty.
func (fm *FileManagerPane) selected() (File, bool) {
	if fm.cursor < 0 || fm.cursor >= len(fm.files) {
		return File{}, false
	}
	return fm.files[fm.cursor], true
}

func (fm *FileManagerPane) selectedName() string {
	if f, ok := fm.selected(); ok {
		return f.info.Name()
	}
	return ""
}

func (fm *FileManagerPane) move(delta int) {
	if len(fm.files) == 0 {
		return
	}
	fm.cursor = util.Min(util.Max(fm.cursor+delta, 0), len(fm.files)-1)
}

// enter descends into the selected directory.
func (fm *FileManagerPane) enter() {
	f, ok := fm.selected()
	if !ok || !f.info.IsDir() {
		return
	}
	if err := fm.readDir(filepath.Join(util.WorkDir, f.info.Name())); err != nil {
		InfoBar.Error(err)
	}
}

// up goes to the parent directory
func (fm *FileManagerPane) up() {
	if err := fm.readDir(filepath.Dir(util.WorkDir)); err != nil {
		InfoBar.Error(err)
		return
	}
}

// split opens the selected file in a vertical split.
func (fm *FileManagerPane) split() {
	f, ok := fm.selected()
	if !ok || f.info.IsDir() {
		return
	}
	buf, err := buffer.NewBufferFromFile(f.info.Name(), buffer.BTDefault)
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

func (fm *FileManagerPane) open() {
	f, ok := fm.selected()
	if !ok || f.info.IsDir() {
		return
	}

	h := PrevTab().CurPane()
	if h == nil {
		fm.newTabOpen()
		return
	}

	open := func() {
		b, err := buffer.NewBufferFromFile(f.info.Name(), buffer.BTDefault)
		if err != nil {
			InfoBar.Error(err)
			return
		}
		fm.Quit()
		Tabs.SetActive(TabIndex(PrevTab()))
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
	f, ok := fm.selected()
	if !ok || f.info.IsDir() {
		return
	}
	fm.QuitWithCmd(fm.NewTabCmd, []string{f.info.Name()})
}

func (fm *FileManagerPane) toggleDotFiles() {
	fm.dotFiles = !fm.dotFiles
	fm.Refresh()
}

func (fm *FileManagerPane) promptDelete() {
	f, ok := fm.selected()
	if !ok {
		return
	}

	kind := "file"
	if f.info.IsDir() {
		kind = "directory"
	}
	prompt := fmt.Sprintf("Are you sure you want to delete the current %s? (y,n,esc)", kind)

	InfoBar.YNPrompt(prompt, func(ok bool, cancel bool) {
		if !ok || cancel {
			return
		}
		fm.RmCmd([]string{f.info.Name()})
		fm.Refresh()
	})
}

func (fm *FileManagerPane) promptRename() {
	f, ok := fm.selected()
	if !ok {
		return
	}
	old := f.info.Name()

	InfoBar.Prompt("Enter a new name: ", "", "", nil, func(name string, cancel bool) {
		if cancel || name == "" {
			return
		}
		fm.RenameCmd([]string{old, name})
		fm.Refresh()
	})
}

func (fm *FileManagerPane) promptCreate(what string, create func([]string)) {
	InfoBar.Prompt("Enter "+what+" name: ", "", "", nil, func(name string, cancel bool) {
		if cancel || name == "" {
			return
		}
		create([]string{name})
		fm.Refresh()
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
				f, ok := fm.selected()
				if !ok {
					return
				}

				if f.info.IsDir() {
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
				fm.toggleDotFiles()
			}
		}
	}
	fm.BufPane.HandleEvent(e)
}

// Display renders the listing into the buffer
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

	end := util.Min(fm.offset+visible, len(fm.files))
	visibleFiles := fm.files[fm.offset:end]

	maxOwnerLen := 0
	maxSizeLen := 0
	maxPermLen := 0
	maxNlinkLen := 0

	for _, f := range visibleFiles {

		ownerName := fm.LookupUser(f.stat.Uid)
		groupName := fm.LookupGroup(f.stat.Gid)

		ownerStrLen := utf8.RuneCountInString(ownerName + " " + groupName)
		if ownerStrLen > maxOwnerLen {
			maxOwnerLen = ownerStrLen
		}
		nlinkLen := utf8.RuneCountInString(strconv.FormatUint(f.stat.Nlink, 10))
		if nlinkLen > maxNlinkLen {
			maxNlinkLen = nlinkLen
		}

		sizeStr := strings.Replace(humanize.Bytes(uint64(f.info.Size())), " ", "", 1)
		if len(sizeStr) > maxSizeLen {
			maxSizeLen = len(sizeStr)
		}
		permStrLen := utf8.RuneCountInString(f.info.Mode().String())
		if permStrLen > maxPermLen {
			maxPermLen = permStrLen
		}
	}

	var sb strings.Builder
	sb.WriteString("  " + util.WorkDir)

	for _, f := range visibleFiles {
		sb.WriteString("\n")
		sb.WriteString("  " + fm.displayFile(f, maxOwnerLen, maxNlinkLen, maxSizeLen, maxPermLen))
		if f.info.IsDir() {
			sb.WriteString("/")
		}
	}

	if len(visibleFiles) == 0 {
		sb.WriteString("\n" + "  No files found")
	}

	eh := fm.Buf.EventHandler
	eh.Remove(fm.Buf.Start(), fm.Buf.End())
	eh.Insert(buffer.Loc{X: 0, Y: 0}, sb.String())

	fm.Cursor.X = 0
	fm.Cursor.Y = 0
	if len(fm.files) > 0 {
		fm.Cursor.Y = fm.cursor - fm.offset + 1
	}
	fm.StartOfText()
	fm.BufPane.Display()
	eh.UndoStack = &buffer.TEStack{}
	eh.RedoStack = &buffer.TEStack{}
}

func (fm *FileManagerPane) displayFile(f File, maxOwnerLen, maxNlinkLen, maxSizeLen, maxPermLen int) string {
	info := f.info
	stat := f.stat

	name := info.Name()
	symName := name
	symlinkPath, symErr := os.Readlink(name)
	if symErr == nil {
		symName += " -> " + symlinkPath
	}

	size := strings.Replace(humanize.Bytes(uint64(info.Size())), " ", "", 1)

	ownerName := fm.LookupUser(stat.Uid)
	groupName := fm.LookupGroup(stat.Gid)

	size = fmt.Sprintf("%*s", maxSizeLen, size)
	ownership := fmt.Sprintf("%-*s", maxOwnerLen, ownerName+" "+groupName)
	perm := fmt.Sprintf("%-*s", maxPermLen, info.Mode().String())
	nLink := fmt.Sprintf("%*s", maxNlinkLen, strconv.FormatUint(f.stat.Nlink, 10))
	mTime := time.Unix(f.stat.Mtim.Sec, f.stat.Mtim.Nsec).Format("Jan _2 15:04")

	return fmt.Sprintf("%s %s %s %s %s %s", perm, nLink, ownership, size, mTime, name)
}

func (fm *FileManagerPane) LookupUser(uid uint32) string {
	usr := strconv.FormatUint(uint64(uid), 10)
	if u, err := user.LookupId(usr); err == nil {
		usr = u.Username
	}
	return usr
}

func (fm *FileManagerPane) LookupGroup(gid uint32) string {
	group := strconv.FormatUint(uint64(gid), 10)
	if g, err := user.LookupGroupId(group); err == nil {
		group = g.Name
	}
	return group
}
