package customerapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	backupPath = "/api/customer-oauth2/cloud-backup"

	// backupPollInterval separates status checks, and retries after a failure.
	backupPollInterval = 5 * time.Second

	// maxBackupFailures is the number of failures in a row that end the wait,
	// about five minutes when each one is immediate.
	maxBackupFailures = 60
)

// RequestCloudBackup queues an export of the latest completed snapshot, or
// finds the one already queued, and returns its ID. It fails if the customer
// hasn't authorised backup access.
func (c *Client) RequestCloudBackup(ctx context.Context, id int) (int, error) {
	params := url.Values{"subscription_id": {strconv.Itoa(id)}}
	var job struct {
		ID int `json:"download_id"`
	}
	err := retryBackup(ctx, func() error {
		resp, err := c.do(ctx, http.MethodPost, backupPath+"?"+params.Encode(), nil)
		if err != nil {
			return err
		}
		return decodeBackupResponse(resp, &job)
	})
	if err != nil {
		return 0, err
	}
	if job.ID <= 0 {
		return 0, fmt.Errorf("missing Cloud backup ID")
	}
	return job.ID, nil
}

// OpenCloudBackup waits for a requested export and opens it. Its contents never
// pass through the package cache. The caller closes the body.
func (c *Client) OpenCloudBackup(ctx context.Context, id, job int) (io.ReadCloser, int64, error) {
	params := url.Values{"subscription_id": {strconv.Itoa(id)}, "download_id": {strconv.Itoa(job)}}
	for {
		var status struct {
			Status string `json:"status"`
			Bytes  int64  `json:"bytes"`
		}
		if err := retryBackup(ctx, func() error {
			return c.getJSON(ctx, backupPath+"?"+params.Encode(), &status)
		}); err != nil {
			return nil, 0, err
		}
		switch status.Status {
		case "pending", "restoring", "archiving":
			if err := waitForBackup(ctx); err != nil {
				return nil, 0, err
			}
		case "completed":
			if status.Bytes <= 0 {
				return nil, 0, fmt.Errorf("empty Cloud backup")
			}
			body, err := c.openBackupFile(ctx, params)
			return body, status.Bytes, err
		default:
			return nil, 0, fmt.Errorf("backup #%d failed or is unavailable", job)
		}
	}
}

// openBackupFile starts the transfer. Only the archive needs longer than the
// normal API timeout, so the caller's context bounds it instead. Redirects are
// refused, which keeps tokens on the API's host.
func (c *Client) openBackupFile(ctx context.Context, params url.Values) (io.ReadCloser, error) {
	stream := *c.httpClient
	stream.Timeout = 0
	stream.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	var body io.ReadCloser
	err := retryBackup(ctx, func() error {
		resp, err := c.doWithClient(ctx, &stream, http.MethodGet, backupPath+"-file?"+params.Encode(), nil, true)
		if err != nil {
			return err
		}
		if resp.StatusCode != http.StatusOK {
			defer resp.Body.Close()
			if err := checkResponse(resp); err != nil {
				return err
			}
			return fmt.Errorf("backup download returned HTTP %d", resp.StatusCode)
		}
		body = resp.Body
		return nil
	})
	return body, err
}

// retryBackup repeats a request through network drops and server outages, since
// an export can take hours to prepare. Any other error is final.
func retryBackup(ctx context.Context, request func() error) error {
	for failures := 1; ; failures++ {
		err := request()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if failures == maxBackupFailures || !isTemporary(err) {
			return err
		}
		if err := waitForBackup(ctx); err != nil {
			return err
		}
	}
}

func waitForBackup(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(backupPollInterval):
		return nil
	}
}

// isTemporary reports whether repeating the same request could succeed.
func isTemporary(err error) bool {
	if response, ok := errors.AsType[*responseError](err); ok {
		return response.status >= 500 || response.status == http.StatusTooManyRequests || response.status == http.StatusRequestTimeout
	}
	_, network := errors.AsType[net.Error](err)
	return network || errors.Is(err, io.ErrUnexpectedEOF)
}

func decodeBackupResponse(resp *http.Response, result any) error {
	defer resp.Body.Close()
	if err := checkResponse(resp); err != nil {
		return err
	}
	return json.NewDecoder(resp.Body).Decode(result)
}
