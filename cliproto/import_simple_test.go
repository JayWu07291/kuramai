package cliproto

import (
	"context"
	"slices"
	"testing"
)

func TestSimpleAccountingMethodsBuildUnambiguousArguments(t *testing.T) {
	t.Parallel()
	src := SimpleAccountingSource{CSVPath: "-in.csv", MapPath: "對應 檔.json"}
	base := []string{"--env", "test", "--json", "import", "simple-accounting", "--file=-in.csv", "--map=對應 檔.json"}
	cases := []struct {
		name string
		call func(*Client) error
		want []string
	}{
		{"預覽", func(c *Client) error {
			_, err := c.PreviewSimpleAccounting(context.Background(), src)
			return err
		}, append(slices.Clone(base), "--preview")},
		{"只寫本機", func(c *Client) error {
			_, err := c.ImportSimpleAccounting(context.Background(), ImportSimpleAccountingRequest{SimpleAccountingSource: src})
			return err
		}, base},
		{"同步", func(c *Client) error {
			_, err := c.ImportSimpleAccounting(context.Background(), ImportSimpleAccountingRequest{SimpleAccountingSource: src, Sync: true})
			return err
		}, append(slices.Clone(base), "--sync")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &stubRunner{stdout: `{"protocol_version":2,"outcome":"ok","sync":null,"error":null,"data":{}}`}
			if err := tc.call(stubClient(t, r)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(r.got.Args, tc.want) {
				t.Errorf("引數 = %v，要 %v", r.got.Args, tc.want)
			}
		})
	}
}
