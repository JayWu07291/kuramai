package main

import (
	"fmt"
	"io"

	"github.com/JayWu07291/kuramai/cliproto"
)

func (c *cli) runVersion(args []string) error {
	c.enableJSON()
	if err := parseFlags(c.newFlagSet("kuramai version"), args); err != nil {
		return err
	}
	c.emit(result{
		data: cliproto.VersionResult{Version: version},
		text: func(w io.Writer) { _, _ = fmt.Fprintf(w, "kuramai %s\n", version) },
	})
	return nil
}
