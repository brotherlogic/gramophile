package main

import (
	"bytes"
	"context"
	"fmt"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
	"github.com/golang/protobuf/proto"
)

func GetGetUser() *CLIModule {
	return &CLIModule{
		Command: "user",
		Help:    "Get the stored user details",
		Execute: executeGetUser,
	}
}

func executeGetUser(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	client := pb.NewGramophileEServiceClient(conn)
	user, err := client.GetUser(ctx, &pb.GetUserRequest{})
	if err != nil {
		return err
	}

	buf := bytes.NewBufferString("")
	proto.MarshalText(buf, user)
	fmt.Printf("%v\n", buf.String())
	return nil
}
