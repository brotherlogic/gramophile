package main

import (
	"context"
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"time"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"

	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/prototext"
)

type CLIModule struct {
	Command string
	Help    string
	Execute func(context.Context, []string) error
}

func buildContext() (context.Context, context.CancelFunc, error) {
	dirname, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}

	text, err := ioutil.ReadFile(fmt.Sprintf("%v/.gramophile", dirname))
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

func runCLI(args []string, modules []*CLIModule, buildCtx func() (context.Context, context.CancelFunc, error), stdout, stderr io.Writer) int {
	host, err := gramclient.Host()
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}

	ctx, cancel, err := buildCtx()
	if err != nil {
		fmt.Fprintf(stdout, "Failure to read gramophile settings (they may not exist), falling back to no auth (%v)\n", err)
		ctx, cancel = context.WithTimeout(context.Background(), time.Minute)
	}
	defer cancel()

	t := time.Now()
	defer func() {
		val, _ := metadata.FromIncomingContext(ctx)
		fmt.Fprintf(stdout, "\nComplete in %v (%v)\n", time.Since(t), val["backend-time"])
	}()

	var commands []string
	for _, module := range modules {
		commands = append(commands, module.Command)
	}
	if len(args) < 2 {
		fmt.Fprintf(stderr, "Usage: gram <command> [args] (available: %v)\n", commands)
		return 1
	}

	for _, module := range modules {
		if module.Command == args[1] {
			if len(args) > 2 && args[2] == "help" {
				fmt.Fprintf(stdout, "%v\n", module.Help)
				return 0
			}

			modArgs := []string{}
			if len(args) > 2 {
				modArgs = args[2:]
			}
			if err := module.Execute(ctx, modArgs); err != nil {
				fmt.Fprintf(stdout, "Error running %v -> %v", args[1], gramclient.DescribeError(host, err))
			}
			return 0
		}
	}

	fmt.Fprintf(stdout, "Unable to run command %v from %v\n", args[1], commands)
	return 0
}

func main() {
	modules := []*CLIModule{GetLogin(),
		GetGetUser(), GetGetSate(),
		GetGetRecord(),
		GetGetConfig(),
		GetWant(),
		GetClean(),
		GetGetIssue(),
		GetArrived(),
		GetListen(),
		GetKeep(),
		GetSleeve(),
		GetWidth(),
		GetOrganisation(),
		GetGoalFolder(),
		GetWantlist(),
		GetFolder(),
		GetScore(),
		GetAdd(),
		GetGetSats(),
		GetLocate(),
		GetWeight(),
		GetSales(),
		GetPackageScore(),
		GetSaleCandidate()}

	if code := runCLI(os.Args, modules, buildContext, os.Stdout, os.Stderr); code != 0 {
		os.Exit(code)
	}
}
