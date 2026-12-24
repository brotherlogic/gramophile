package main

import (
	"fmt"
	"log"
	"os"
	"runtime/debug"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
	"github.com/brotherlogic/gramophile/selfupdate"
)

var (
	Version       = "dev"
	readBuildInfo = debug.ReadBuildInfo
)

func resolveVersion() string {
	return selfupdate.ResolveVersion(Version, readBuildInfo)
}

func main() {
	selfupdate.CleanupOldBinary("")

	conn, host, err := gramclient.NewClient()
	if err != nil {
		log.Fatalf("Failed to dial gramophile: %v", err)
	}
	defer conn.Close()

	client := pb.NewGramophileEServiceClient(conn)
	m := InitialModel(client, client, client)
	m.host = host
	m.version = resolveVersion()
	m.updater = NewGitHubUpdater()
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		fmt.Printf("Alas, there's been an error: %v\n", err)
		os.Exit(1)
	}
}
