package main

import (
	"context"
	"io/ioutil"
	"log"
	"os"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
	"github.com/golang/protobuf/proto"
)

func GetGetConfig() *CLIModule {
	return &CLIModule{
		Command: "config",
		Help:    "Get the user config",
		Execute: executeGetConfig,
	}
}

func executeGetConfig(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	client := pb.NewGramophileEServiceClient(conn)

	if len(args) == 0 {
		user, err := client.GetUser(ctx, &pb.GetUserRequest{})
		if err != nil {
			return err
		}

		if user.GetUser().GetConfig() == nil {
			proto.MarshalText(os.Stdout, &pb.GramophileConfig{Basis: pb.Basis_GRAMOPHILE})
		} else {
			proto.MarshalText(os.Stdout, user.GetUser().GetConfig())
		}
	} else {
		gconfig := &pb.GramophileConfig{}
		data, err := ioutil.ReadFile(args[0])
		if err != nil {
			log.Fatalf("Unable to read file: %v", err)
		}
		err = proto.UnmarshalText(string(data), gconfig)
		if err != nil {
			log.Fatalf("Problem parsing config file: %v", err)
		}

		_, err = client.SetConfig(ctx, &pb.SetConfigRequest{Config: gconfig})
		if err != nil {
			log.Fatalf("Error setting config: %v", err)
		}
	}

	return nil
}
