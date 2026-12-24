package main

import (
	"context"
	"net/http"

	"github.com/brotherlogic/gramophile/selfupdate"
)

type UpdateRelease = selfupdate.Release

type Updater interface {
	CheckForUpdate(ctx context.Context, currentVersion string) (*UpdateRelease, error)
	DownloadAndApply(ctx context.Context, release *UpdateRelease, targetPath string) error
	Restart(targetPath string) error
}

type GitHubUpdater struct {
	BaseURL     string
	HTTPClient  *http.Client
	GOOS        string
	GOARCH      string
	restartFunc func(targetPath string) error
	inner       *selfupdate.GitHubUpdater
}

func NewGitHubUpdater() *GitHubUpdater {
	inner := selfupdate.NewGitHubUpdater("gramophile", "gramophile-tui")
	return &GitHubUpdater{
		BaseURL:    inner.BaseURL,
		HTTPClient: inner.HTTPClient,
		GOOS:       inner.GOOS,
		GOARCH:     inner.GOARCH,
		inner:      inner,
	}
}

func (u *GitHubUpdater) delegate() *selfupdate.GitHubUpdater {
	var base selfupdate.GitHubUpdater
	if u.inner != nil {
		base = *u.inner
	} else {
		base = *selfupdate.NewGitHubUpdater("gramophile", "gramophile-tui")
	}
	if u.BaseURL != "" {
		base.BaseURL = u.BaseURL
	}
	if u.HTTPClient != nil {
		base.HTTPClient = u.HTTPClient
	}
	if u.GOOS != "" {
		base.GOOS = u.GOOS
	}
	if u.GOARCH != "" {
		base.GOARCH = u.GOARCH
	}
	if u.restartFunc != nil {
		base.RestartFunc = u.restartFunc
	}
	return &base
}

func (u *GitHubUpdater) CheckForUpdate(ctx context.Context, currentVersion string) (*UpdateRelease, error) {
	return u.delegate().CheckForUpdate(ctx, currentVersion)
}

func (u *GitHubUpdater) DownloadAndApply(ctx context.Context, release *UpdateRelease, targetPath string) error {
	return u.delegate().DownloadAndApply(ctx, release, targetPath)
}

func (u *GitHubUpdater) Restart(targetPath string) error {
	return u.delegate().Restart(targetPath)
}
