package action

import (
	"github.com/micro-editor/micro/v2/internal/buffer"
	"github.com/micro-editor/micro/v2/internal/config"
	"github.com/micro-editor/micro/v2/internal/display"
	"github.com/micro-editor/micro/v2/internal/screen"
	"github.com/micro-editor/micro/v2/internal/views"
)

// InfoBar is a global info bar
var InfoBar *InfoPane

// LogBufPane is a global log buffer
var LogBufPane *BufPane

// ErrBufPane is a global error buffer
var ErrBufPane *BufPane

var FileManager *FileManagerPane

// InitGlobals initializes the global variables
func InitGlobals() {
	InfoBar = NewInfoBar()
	buffer.LogBuf = buffer.NewBufferFromString("", "", buffer.BTLog)
	buffer.LogBuf.SetName("Log")
	buffer.ErrBuf = buffer.NewBufferFromString("", "", buffer.BTLog)
	buffer.ErrBuf.SetName("Error")
	InitFileManager()
}

func InitFileManager() {
	width, height := screen.Screen.Size()
	iOffset := config.GetInfoBarOffset()
	b := buffer.NewBufferFromString("", "", buffer.BTLog)
	b.SetOptionNative("ruler", false)
	b.SetName("filemanager")
	t := new(Tab)
	t.Node = views.NewRoot(0, 0, width, height-iOffset)
	t.UIWindow = display.NewUIWindow(t.Node)
	t.release = true

	e := NewBufPaneFromBuf(b, t)
	e.SetID(t.ID())

	FileManager = NewFileManagerPaneFromBuf(b, t)
}

// GetInfoBar returns the infobar pane
func GetInfoBar() *InfoPane {
	return InfoBar
}

// WriteLog writes a string to the log buffer
func WriteLog(s string) {
	buffer.WriteLog(s)
	if LogBufPane != nil {
		LogBufPane.CursorEnd()
	}
}

// WriteErr writes a error to the err buffer
func WriteErr(err error) {
	buffer.WriteErr(err)
	if ErrBufPane != nil {
		ErrBufPane.CursorEnd()
	}
}

// OpenLogBuf opens the log buffer from the current bufpane
// If the current bufpane is a log buffer nothing happens,
// otherwise the log buffer is opened in a horizontal split
func (h *BufPane) OpenLogBuf() {
	LogBufPane = h.HSplitBuf(buffer.LogBuf)
	LogBufPane.CursorEnd()
}
