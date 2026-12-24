package main

import (
	"context"
	"strconv"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
)

func GetFolder() *CLIModule {
	return &CLIModule{
		Command:      "folder",
		Help:         "Move the record",
		Experimental: true,
		Execute:      executeFolder,
	}
}

func executeFolder(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	iid, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return err
	}

	folderId, err := strconv.ParseInt(args[1], 10, 32)
	if err != nil {
		return err
	}

	client := pb.NewGramophileEServiceClient(conn)
	_, err = client.SetIntent(ctx, &pb.SetIntentRequest{
		InstanceId: iid,
		Intent: &pb.Intent{
			NewFolder: int32(folderId),
		},
	})
	return err
}
