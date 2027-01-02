package guitest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	callTimeout  = 30 * time.Second
	pollInterval = 20 * time.Millisecond
)

type ProtocolError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *ProtocolError) Error() string { return e.Code + ": " + e.Message }

type WindowInfo struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	URL     string `json:"url"`
	Focused bool   `json:"focused"`
	Visible bool   `json:"visible"`
}

type Client struct {
	window atomic.Int64
	touch  atomic.Bool

	conn  net.Conn
	close func() error

	mu      sync.Mutex
	r       *bufio.Reader
	partial []byte
	id      int
	late    int
	broken  error
}

func newClient(conn net.Conn) *Client {
	c := &Client{conn: conn, close: sync.OnceValue(conn.Close), r: bufio.NewReader(conn)}
	c.SetWindow(1)
	return c
}

func DialTimeout(sockPath string, timeout time.Duration) (*Client, error) {
	return dialUntil(sockPath, timeout, nil)
}

var errStopped = errors.New("app 還沒開始監聽就結束了")

func dialUntil(sockPath string, timeout time.Duration, stopped <-chan struct{}) (*Client, error) {
	deadline := time.Now().Add(timeout)
	err := os.ErrDeadlineExceeded
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, fmt.Errorf("%v 內連不上 %s：%w", timeout, sockPath, err)
		}
		conn, dialErr := (&net.Dialer{Timeout: remaining}).Dial("unix", sockPath)
		if dialErr == nil {
			return newClient(conn), nil
		}
		err = dialErr
		select {
		case <-stopped:
			return nil, errStopped
		case <-time.After(min(pollInterval, time.Until(deadline))):
		}
	}
}

func (c *Client) SetWindow(id int) { c.window.Store(int64(id)) }

func (c *Client) SetTouch(on bool) { c.touch.Store(on) }

func (c *Client) Close() error { return c.close() }

func (c *Client) call(method string, params map[string]any, timeout time.Duration, result any) error {
	return c.callUntil(method, params, time.Now().Add(timeout), false, result)
}

func (c *Client) callUntil(method string, params map[string]any, deadline time.Time, mayAnswerLate bool, result any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.broken != nil {
		return c.broken
	}
	if !time.Now().Before(deadline) {
		return fmt.Errorf("%s 還沒送出：%w", method, os.ErrDeadlineExceeded)
	}
	c.id++
	line, err := json.Marshal(map[string]any{"id": c.id, "method": method, "params": params})
	if err != nil {
		return err
	}
	answer, err := c.roundTrip(append(line, '\n'), deadline, mayAnswerLate)
	if c.late == c.id {
		return fmt.Errorf("%s 沒有及時回應：%w", method, err)
	}
	if err != nil {
		c.broken = fmt.Errorf("automation 連線在 %s 中斷：%w", method, err)
		return errors.Join(c.broken, c.Close())
	}
	if answer.Error != nil {
		return answer.Error
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(answer.Result, result)
}

type response struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *ProtocolError  `json:"error"`
}

func (r response) validate() error {
	result := bytes.TrimSpace(r.Result)
	answered := len(result) > 0 && !bytes.Equal(result, []byte("null"))
	switch {
	case answered && r.Error != nil:
		return errors.New("回應同時有 result 和 error")
	case !answered && r.Error == nil:
		return errors.New("回應沒有 result 也沒有 error")
	}
	return nil
}

func (c *Client) roundTrip(line []byte, deadline time.Time, mayAnswerLate bool) (response, error) {
	if err := c.conn.SetDeadline(deadline); err != nil {
		return response{}, err
	}
	if _, err := c.conn.Write(line); err != nil {
		return response{}, err
	}
	for {
		raw, err := c.r.ReadBytes('\n')
		c.partial = append(c.partial, raw...)
		if err != nil {
			if mayAnswerLate && errors.Is(err, os.ErrDeadlineExceeded) {
				c.late = c.id
			}
			return response{}, err
		}
		var res response
		err = json.Unmarshal(c.partial, &res)
		c.partial = nil
		if err != nil {
			return res, err
		}
		if res.ID > 0 && res.ID <= c.late {
			continue
		}
		if res.ID != c.id {
			return res, fmt.Errorf("回應的 id 是 %d，要 %d", res.ID, c.id)
		}
		return res, res.validate()
	}
}

func (c *Client) inWindow(extra map[string]any) map[string]any {
	params := map[string]any{"window": c.window.Load()}
	maps.Copy(params, extra)
	return params
}

func (c *Client) Windows() ([]WindowInfo, error) {
	var res struct {
		Windows []WindowInfo `json:"windows"`
	}
	err := c.call("windows", nil, callTimeout, &res)
	return res.Windows, err
}

type treeResult struct {
	Nodes []Node `json:"nodes"`
}

func (c *Client) Tree() ([]Node, error) {
	var res treeResult
	err := c.call("tree", c.inWindow(nil), callTimeout, &res)
	return res.Nodes, err
}

func (c *Client) treeUntil(deadline time.Time) ([]Node, error) {
	var res treeResult
	err := c.callUntil("tree", c.inWindow(nil), deadline, true, &res)
	return res.Nodes, err
}

func (c *Client) Idle(timeout time.Duration) error {
	return c.call("idle", c.inWindow(map[string]any{"timeout": max(timeout.Milliseconds(), 1)}), timeout+callTimeout, nil)
}

func (c *Client) act(target map[string]any, action string, extra map[string]any) error {
	params := c.inWindow(extra)
	maps.Copy(params, target)
	params["action"] = action
	return c.call("act", params, callTimeout, nil)
}

func (c *Client) Act(key, action string, extra map[string]any) error {
	if err := c.act(map[string]any{"key": key}, action, extra); err != nil {
		return fmt.Errorf("%s %q：%w", action, key, err)
	}
	return nil
}

func (c *Client) Press(key string) error { return c.Act(key, "press", nil) }

func (c *Client) PressID(id string) error { return c.act(map[string]any{"id": id}, "press", nil) }

func (c *Client) Fill(key, text string) error {
	return c.Act(key, "setValue", map[string]any{"text": text})
}

var pointerEvents = map[string]bool{"pointerMove": true, "pointerDown": true, "pointerUp": true, "click": true}

func (c *Client) Input(events []map[string]any) error {
	sent := make([]map[string]any, len(events))
	for i, ev := range events {
		sent[i] = maps.Clone(ev)
		if kind, _ := ev["type"].(string); c.touch.Load() && pointerEvents[kind] {
			sent[i]["touch"] = true
		}
	}
	return c.call("input", c.inWindow(map[string]any{"events": sent}), callTimeout, nil)
}

func (c *Client) Tap(key string) error {
	nodes, err := c.Tree()
	if err != nil {
		return err
	}
	n, err := tapTarget(nodes, key)
	if err != nil {
		return fmt.Errorf("不能點 key %q：%w，畫面：\n%s", key, err, FormatTree(nodes))
	}
	return c.Input([]map[string]any{{"type": "click", "x": n.Bounds.X + n.Bounds.W/2, "y": n.Bounds.Y + n.Bounds.H/2}})
}

func (c *Client) Capture() ([]byte, error) {
	var res struct {
		PNG []byte `json:"png"`
	}
	err := c.call("capture", c.inWindow(nil), callTimeout, &res)
	return res.PNG, err
}

func (c *Client) Menu(path ...string) error {
	return c.call("menu", c.inWindow(map[string]any{"path": path}), callTimeout, nil)
}

func (c *Client) WaitUntil(timeout time.Duration, desc string, pred func([]Node) bool) error {
	deadline := time.Now().Add(timeout)
	var last []Node
	for {
		nodes, err := c.treeUntil(deadline)
		if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
			return fmt.Errorf("等待「%s」時讀不到畫面：%w", desc, err)
		}
		if err == nil {
			last = nodes
		}
		remaining := time.Until(deadline)
		if err != nil || remaining <= 0 {
			return fmt.Errorf("%v 內沒有等到「%s」：%w，最後讀到的畫面：\n%s", timeout, desc, os.ErrDeadlineExceeded, FormatTree(last))
		}
		if pred(nodes) {
			return nil
		}
		time.Sleep(min(pollInterval, remaining))
	}
}

func (c *Client) WaitKey(timeout time.Duration, key string) error {
	return c.WaitUntil(timeout, "出現 key "+key, func(nodes []Node) bool { return HasKey(nodes, key) })
}

func (c *Client) WaitGone(timeout time.Duration, key string) error {
	return c.WaitUntil(timeout, "key "+key+" 消失", func(nodes []Node) bool { return !HasKey(nodes, key) })
}

func (c *Client) WaitText(timeout time.Duration, substr string) error {
	return c.WaitUntil(timeout, "出現文字 "+substr, func(nodes []Node) bool { return HasText(nodes, substr) })
}
