package main

import (
	"context"
	"strconv"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
)

func GetSleeve() *CLIModule {
	return &CLIModule{
		Command:      "sleeve",
		Help:         "Sets sleeve",
		Experimental: true,
		Execute:      executeSleeve,
	}
}

func executeSleeve(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	iid, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return err
	}

	client := pb.NewGramophileEServiceClient(conn)
	_, err = client.SetIntent(ctx, &pb.SetIntentRequest{
		InstanceId: iid,
		Intent: &pb.Intent{
			Sleeve: args[1],
		},
	})
	return err
}
