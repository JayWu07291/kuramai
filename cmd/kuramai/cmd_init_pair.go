package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	kuramaisync "github.com/JayWu07291/kuramai/sync"
)

func (c *cli) runInit(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai init")
	endpoint := fs.String("endpoint", "", "R2 S3 endpoint URL（必填）")
	bucket := fs.String("bucket", "", "R2 bucket 名稱（必填）")
	accessKey := fs.String("access-key", "", "R2 Access Key ID（必填）")
	secretKey := fs.String("secret-key", "", "R2 Secret Access Key（必填）")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	var missing []string
	for name, val := range map[string]string{
		"--endpoint":   strings.TrimSpace(*endpoint),
		"--bucket":     strings.TrimSpace(*bucket),
		"--access-key": strings.TrimSpace(*accessKey),
		"--secret-key": strings.TrimSpace(*secretKey),
	} {
		if val == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return usageErrorf("init 缺少必填旗標：%s", strings.Join(missing, "、"))
	}

	dir, err := c.d.dataDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	credStore, err := c.d.credStore(dir)
	if err != nil {
		return err
	}

	keyID, key, err := kuramaisync.NewSnapshotKey(c.d.rand)
	if err != nil {
		return err
	}
	creds := kuramaisync.Credentials{
		Env:             c.env.val,
		Endpoint:        strings.TrimSpace(*endpoint),
		Bucket:          strings.TrimSpace(*bucket),
		AccessKeyID:     strings.TrimSpace(*accessKey),
		SecretAccessKey: strings.TrimSpace(*secretKey),
		KeyID:           keyID,
		Key:             key,
	}
	if err := credStore.Save(creds); err != nil {
		return err
	}
	recoveryKey, err := kuramaisync.EncodeRecoveryKey(keyID, key)
	if err != nil {
		return err
	}

	_, _ = fmt.Fprintf(c.d.stdout, "已完成 %s 環境憑證初始化（key_id=%s）。\n請立即將以下復原金鑰存入 1Password（還原歷史快照時需要）：\n%s\n",
		c.env.val, keyID, recoveryKey)
	return nil
}

func (c *cli) runPair(_ context.Context, args []string) error {
	fs := c.newFlagSet("kuramai pair")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	dir, err := c.d.dataDir()
	if err != nil {
		return err
	}
	credStore, err := c.d.credStore(dir)
	if err != nil {
		return err
	}
	creds, err := credStore.Load(c.env.val)
	if err != nil {
		return err
	}
	pairStr, err := kuramaisync.EncodePair(creds)
	if err != nil {
		return err
	}
	qrText, err := renderTerminalQR(pairStr)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(c.d.stdout, "%s\n配對字串（請掃描上方 QR code 或複製貼至 iPhone App）：\n%s\n", qrText, pairStr)
	return nil
}

func (c *cli) runRotateKey(ctx context.Context, args []string) error {
	fs := c.newFlagSet("kuramai rotate-key")
	accessKey := fs.String("access-key", "", "新的 R2 Access Key ID（須與 --secret-key 同時提供或同時省略）")
	secretKey := fs.String("secret-key", "", "新的 R2 Secret Access Key（須與 --access-key 同時提供或同時省略）")
	if err := c.parseWithEnv(fs, args); err != nil {
		return err
	}
	ak := strings.TrimSpace(*accessKey)
	sk := strings.TrimSpace(*secretKey)
	if (ak == "") != (sk == "") {
		return usageErrorf("--access-key 與 --secret-key 必須同時提供或同時省略")
	}

	ec, err := c.openEnv(ctx)
	if err != nil {
		return err
	}
	defer ec.close()

	recoveryKey, err := ec.coord.RotateKey(ctx, ak, sk)
	if err != nil {
		if recoveryKey != "" {
			_, _ = fmt.Fprintf(c.d.stdout, "新快照已上傳至 R2，但本機金鑰輪換未完成。\n必須保存以下復原金鑰（建議存入 1Password），以免無法解密雲端最新快照：\n%s\n",
				recoveryKey)
		}
		return err
	}
	_, _ = fmt.Fprintf(c.d.stdout, "已完成 %s 環境金鑰輪換並上傳新快照。\n請立即將以下新復原金鑰存入 1Password，並重新執行 kuramai pair --env %s 配對手機：\n%s\n",
		c.env.val, c.env.val, recoveryKey)
	return nil
}
