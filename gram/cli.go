package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
	"github.com/brotherlogic/gramophile/selfupdate"

	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/prototext"
)

type CLIModule struct {
	Command      string
	Help         string
	Experimental bool
	Execute      func(context.Context, []string) error
	LocalExecute func(context.Context, []string, io.Writer, io.Writer) error
}

var isTerminalWriter = IsTerminal

func buildContext() (context.Context, context.CancelFunc, error) {
	dirname, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}

	text, err := os.ReadFile(fmt.Sprintf("%v/.gramophile", dirname))
	if err != nil {
		return nil, nil, err
	}

	user := &pb.GramophileAuth{}
	err = prototext.Unmarshal(text, user)
	if err != nil {
		return nil, nil, err
	}

	mContext := metadata.AppendToOutgoingContext(context.Background(), "auth-token", user.GetToken())
	ctx, cancel := context.WithTimeout(mContext, time.Minute*30)
	return ctx, cancel, nil
}

func isHelpFlag(arg string) bool {
	return arg == "help" || arg == "-h" || arg == "--help"
}

func isVersionFlag(arg string) bool {
	return arg == "version" || arg == "-v" || arg == "--version"
}

func findModule(modules []*CLIModule, cmd string) *CLIModule {
	for _, module := range modules {
		if module.Command == cmd {
			return module
		}
	}
	return nil
}

func printUsage(w io.Writer, modules []*CLIModule) {
	var blessed, experimental []*CLIModule
	for _, m := range modules {
		if m.Experimental {
			experimental = append(experimental, m)
		} else {
			blessed = append(blessed, m)
		}
	}

	fmt.Fprintf(w, "Usage: gram <command> [args]\n\n")
	fmt.Fprintf(w, "Blessed v1 commands:\n")
	for _, m := range blessed {
		fmt.Fprintf(w, "  %-16s %s\n", m.Command, m.Help)
	}
	fmt.Fprintf(w, "  %-16s %s\n", "version", "Print the gram CLI version")
	fmt.Fprintf(w, "  %-16s %s\n", "help", "Show this help message")

	if len(experimental) > 0 {
		fmt.Fprintf(w, "\nExperimental commands:\n")
		for _, m := range experimental {
			fmt.Fprintf(w, "  %-16s %s\n", m.Command, m.Help)
		}
	}

	fmt.Fprintf(w, "\nRun 'gram <command> --help' for command-specific help.\n")
}

func runCLI(args []string, modules []*CLIModule, buildCtx func() (context.Context, context.CancelFunc, error), stdout, stderr io.Writer) int {
	if len(args) < 2 {
		printUsage(stdout, modules)
		return 0
	}

	cmd := args[1]
	if isHelpFlag(cmd) {
		if cmd == "help" && len(args) > 2 {
			target := args[2]
			if target == "help" {
				printUsage(stdout, modules)
				return 0
			}
			if target == "version" {
				fmt.Fprintf(stdout, "Print the gram CLI version\n")
				return 0
			}
			if m := findModule(modules, target); m != nil {
				fmt.Fprintf(stdout, "%v\n", m.Help)
				return 0
			}
			fmt.Fprintf(stderr, "Unknown command %q. Run 'gram help' for available commands.\n", target)
			return 1
		}
		printUsage(stdout, modules)
		return 0
	}

	if isVersionFlag(cmd) {
		fmt.Fprintf(stdout, "gram %s\n", resolveVersion())
		return 0
	}

	module := findModule(modules, cmd)
	if module == nil {
		fmt.Fprintf(stderr, "Unknown command %q. Run 'gram help' for available commands.\n", cmd)
		return 1
	}

	if len(args) > 2 && isHelpFlag(args[2]) {
		fmt.Fprintf(stdout, "%v\n", module.Help)
		return 0
	}

	if module.LocalExecute != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		modArgs := []string{}
		if len(args) > 2 {
			modArgs = args[2:]
		}
		if err := module.LocalExecute(ctx, modArgs, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return 1
		}
		return 0
	}

	host, err := gramclient.Host()
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}

	ctx, cancel, err := buildCtx()
	if err != nil {
		fmt.Fprintf(stderr, "Failure to read gramophile settings (they may not exist), falling back to no auth (%v)\n", err)
		ctx, cancel = context.WithTimeout(context.Background(), time.Minute)
	}
	defer cancel()

	emitUpdateNotice := checkUpdateNotice(cmd, resolveVersion(), stderr)
	defer emitUpdateNotice()

	t := time.Now()
	modArgs := []string{}
	if len(args) > 2 {
		modArgs = args[2:]
	}
	if err := module.Execute(ctx, modArgs); err != nil {
		fmt.Fprintf(stderr, "Error running %v -> %v\n", cmd, gramclient.DescribeError(host, err))
		return 1
	}

	if isTerminalWriter(stdout) {
		val, _ := metadata.FromIncomingContext(ctx)
		fmt.Fprintf(stdout, "\nComplete in %v (%v)\n", time.Since(t), val["backend-time"])
	}
	return 0
}

func defaultModules() []*CLIModule {
	return []*CLIModule{
		// Blessed v1 commands
		GetLogin(),
		GetGetUser(),
		GetGetSate(),
		GetGetConfig(),
		GetOrganisation(),
		GetLocate(),
		GetUpdate(),

		// Experimental commands
		GetGetRecord(),
		GetWant(),
		GetWantlist(),
		GetSales(),
		GetSaleCandidate(),
		GetClean(),
		GetListen(),
		GetScore(),
		GetPackageScore(),
		GetKeep(),
		GetSleeve(),
		GetWidth(),
		GetWeight(),
		GetArrived(),
		GetFolder(),
		GetGoalFolder(),
		GetAdd(),
		GetGetSats(),
		GetGetIssue(),
	}
}

func main() {
	selfupdate.CleanupOldBinary("")
	if code := runCLI(os.Args, defaultModules(), buildContext, os.Stdout, os.Stderr); code != 0 {
		os.Exit(code)
	}
}
