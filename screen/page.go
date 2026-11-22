package screen

import (
	"errors"
	"net"
	"net/url"

	"github.com/JayWu07291/kuramai/rules"
)

type Page[T any] struct {
	Loaded  bool
	Loading bool
	Content T
	Error   string

	asked bool
}

func (p Page[T]) NeedsRead() bool { return !p.asked && !p.Loading }

func (p *Page[T]) reopen() { p.asked = false }

func (p *Page[T]) show(content T, ok bool) {
	p.asked = true
	if ok {
		p.Loaded, p.Content = true, content
	}
}

func (p *Page[T]) load() { p.Loading, p.Error = true, "" }

func (p *Page[T]) stop(err error) {
	p.Loading = false
	if err != nil {
		p.Error = errorText(err)
	}
}

func (p *Page[T]) finish(content T, err error) {
	p.stop(err)
	if err != nil {
		return
	}
	p.Loaded, p.Content, p.Error = true, content, ""
}

func errorText(err error) string {
	var input *rules.InputError
	if errors.As(err, &input) {
		return input.Message
	}
	var conflict *rules.ConflictError
	if errors.As(err, &conflict) {
		return "另一台裝置改過或刪除了這筆交易"
	}
	var sent *url.Error
	var network net.Error
	if errors.As(err, &sent) && errors.As(err, &network) {
		return "連不上伺服器"
	}
	return err.Error()
}
