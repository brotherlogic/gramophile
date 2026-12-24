package main

import (
	"context"
	"strconv"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
)

func GetScore() *CLIModule {
	return &CLIModule{
		Command:      "score",
		Help:         "score release",
		Experimental: true,
		Execute:      executeScore,
	}
}

func executeScore(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	iid, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return err
	}

	score, err := strconv.ParseInt(args[1], 10, 32)
	if err != nil {
		return err
	}

	client := pb.NewGramophileEServiceClient(conn)
	_, err = client.SetIntent(ctx, &pb.SetIntentRequest{
		InstanceId: iid,
		Intent: &pb.Intent{
			NewScore: int32(score),
		},
	})
	return err
}
