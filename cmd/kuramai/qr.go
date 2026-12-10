package main

import (
	"fmt"
	"strings"

	"rsc.io/qr"
)

func renderTerminalQR(text string) (string, error) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return "", fmt.Errorf("產生 QR code：%w", err)
	}
	const quiet = 2
	total := code.Size + quiet*2
	isLight := func(x, y int) bool {
		qx, qy := x-quiet, y-quiet
		if qx < 0 || qy < 0 || qx >= code.Size || qy >= code.Size {
			return true
		}
		return !code.Black(qx, qy)
	}
	var sb strings.Builder
	for y := 0; y < total; y += 2 {
		for x := 0; x < total; x++ {
			top := isLight(x, y)
			bot := true
			if y+1 < total {
				bot = isLight(x, y+1)
			}
			switch {
			case top && bot:
				sb.WriteRune('█')
			case top && !bot:
				sb.WriteRune('▀')
			case !top && bot:
				sb.WriteRune('▄')
			default:
				sb.WriteRune(' ')
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String(), nil
}
