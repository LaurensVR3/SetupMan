//go:build !windows

package input

import "time"

// Watcher does nothing outside Windows.
type Watcher struct{}

func Start(press func(source string)) (*Watcher, error)        { return nil, ErrUnsupported }
func (w *Watcher) SetHotkey(spec string) error                 { return ErrUnsupported }
func (w *Watcher) SetButton(b *Button)                         {}
func (w *Watcher) Learn(timeout time.Duration) (Button, error) { return Button{}, ErrUnsupported }
func (w *Watcher) Close()                                      {}
