package database

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/rds/auth"
	"github.com/jackc/pgx/v5"

	appconfig "datavim/internal/config"
)

type AuthProgress struct {
	Profile, URL, Code, Output, Message string
	Waiting                             bool
}
type authProgressKey struct{}

func ReportAuth(ctx context.Context, progress AuthProgress) {
	if report, ok := ctx.Value(authProgressKey{}).(func(AuthProgress)); ok && ctx.Err() == nil {
		report(progress)
	}
}
func iamToken(ctx context.Context, p appconfig.Profile, pg *pgx.ConnConfig) (string, error) {
	region := p.Str("region")
	if region == "" {
		region = "us-east-1"
	}
	profile := p.Str("aws_profile")
	if profile == "" {
		profile = "default"
	}
	generate := func() (string, error) {
		cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithSharedConfigProfile(profile), awsconfig.WithRegion(region))
		if err != nil {
			return "", err
		}
		return auth.BuildAuthToken(ctx, net.JoinHostPort(pg.Host, fmt.Sprint(pg.Port)), region, pg.User, cfg.Credentials)
	}
	return tokenWithSSORenewal(ctx, profile, generate, func(ctx context.Context, profile string) error { return deviceLogin(ctx, profile, exec.CommandContext) })
}
func tokenWithSSORenewal(ctx context.Context, profile string, generate func() (string, error), login func(context.Context, string) error) (string, error) {
	token, err := generate()
	if err == nil {
		return token, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	message := strings.ToLower(err.Error())
	if !strings.Contains(message, "sso") && !strings.Contains(message, "token") {
		return "", fmt.Errorf("AWS credentials for %s: %w", profile, err)
	}
	if err = login(ctx, profile); err != nil {
		return "", err
	}
	ReportAuth(ctx, AuthProgress{Profile: profile, Message: "AWS sign-in complete. Connecting to PostgreSQL…"})
	token, err = generate()
	if err != nil {
		return "", fmt.Errorf("AWS credentials after sign-in for %s: %w", profile, err)
	}
	return token, nil
}

type authTranscript struct {
	mu       sync.Mutex
	progress AuthProgress
	report   func(AuthProgress)
}

var authURL = regexp.MustCompile(`https://[^\s<>"']+`)
var authCode = regexp.MustCompile(`\b[A-Z0-9]{4,6}-[A-Z0-9]{4,6}\b`)

func (t *authTranscript) line(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	t.mu.Lock()
	if len(t.progress.Output)+len(line)+1 <= 32768 {
		t.progress.Output += line + "\n"
	}
	for _, url := range authURL.FindAllString(line, -1) {
		if t.progress.URL == "" || strings.Contains(strings.ToLower(url), "user_code=") {
			t.progress.URL = url
		}
	}
	if code := authCode.FindString(line); code != "" {
		t.progress.Code = code
	}
	progress := t.progress
	t.mu.Unlock()
	t.report(progress)
}
func (t *authTranscript) snapshot() AuthProgress { t.mu.Lock(); defer t.mu.Unlock(); return t.progress }

type authLineWriter struct {
	buffer     bytes.Buffer
	output     bytes.Buffer
	transcript *authTranscript
}

func (w *authLineWriter) Write(data []byte) (int, error) {
	n := len(data)
	if w.output.Len() < 32768 {
		w.output.Write(data[:min(len(data), 32768-w.output.Len())])
	}
	for len(data) > 0 {
		index := bytes.IndexByte(data, '\n')
		if index < 0 {
			if w.buffer.Len() < 32768 {
				w.buffer.Write(data[:min(len(data), 32768-w.buffer.Len())])
			}
			break
		}
		if w.buffer.Len() < 32768 {
			w.buffer.Write(data[:min(index, 32768-w.buffer.Len())])
		}
		w.transcript.line(w.buffer.String())
		w.buffer.Reset()
		data = data[index+1:]
	}
	return n, nil
}
func (w *authLineWriter) flush() {
	if w.buffer.Len() > 0 {
		w.transcript.line(w.buffer.String())
		w.buffer.Reset()
	}
}
func deviceLogin(ctx context.Context, profile string, command func(context.Context, string, ...string) *exec.Cmd) error {
	ReportAuth(ctx, AuthProgress{Profile: profile, Waiting: true, Message: "AWS sign-in is required. Requesting a device code…"})
	transcript := &authTranscript{progress: AuthProgress{Profile: profile, Waiting: true, Message: "Waiting for AWS sign-in. Open the URL below in your browser."}, report: func(progress AuthProgress) { ReportAuth(ctx, progress) }}
	cmd := command(ctx, "aws", "sso", "login", "--profile", profile, "--use-device-code", "--no-browser", "--no-cli-pager")
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1", "AWS_PAGER=", "AWS_CLI_AUTO_PROMPT=off")
	stdout := &authLineWriter{transcript: transcript}
	stderr := &authLineWriter{transcript: transcript}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	stdout.flush()
	stderr.flush()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		output := strings.TrimSpace(stderr.output.String())
		if output == "" {
			output = strings.TrimSpace(transcript.snapshot().Output)
		}
		if output == "" {
			output = err.Error()
		}
		summary := output
		if index := strings.LastIndexByte(output, '\n'); index >= 0 {
			summary = strings.TrimSpace(output[index+1:])
		}
		if summary != output {
			summary += "\n\n" + output
		}
		return fmt.Errorf("AWS device sign-in failed for %s: %s", profile, summary)
	}
	return nil
}

func WithAuthProgress(ctx context.Context, report func(AuthProgress)) context.Context {
	return context.WithValue(ctx, authProgressKey{}, report)
}
