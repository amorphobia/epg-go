package collect

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Detect gzip by content. net/http may already have decompressed a response
// carrying Content-Encoding, while many .gz feeds are sent as plain files.
func download(ctx context.Context, client *http.Client, endpoint string, limit int64, parse func(io.Reader) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "epg-go/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	raw := bufio.NewReader(resp.Body)
	var body io.Reader = raw
	if magic, _ := raw.Peek(2); string(magic) == "\x1f\x8b" {
		z, err := gzip.NewReader(raw)
		if err != nil {
			return err
		}
		defer z.Close()
		body = z
	}
	r := &io.LimitedReader{R: body, N: limit + 1}
	if err := parse(r); err != nil {
		return err
	}
	// Check the gzip trailer and the size even if the parser stopped early.
	if _, err := io.Copy(io.Discard, r); err != nil {
		return err
	}
	if r.N == 0 {
		return errors.New("uncompressed response too large")
	}
	return nil
}
