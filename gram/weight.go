package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
)

func GetWeight() *CLIModule {
	return &CLIModule{
		Command:      "weight",
		Help:         "weight",
		Experimental: true,
		Execute:      executeWeight,
	}
}

func executeWeight(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return fmt.Errorf("unable to reach gramophile: %w", err)
	}
	defer conn.Close()

	iid, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return err
	}

	weight, err := strconv.ParseFloat(args[1], 10)
	if err != nil {
		return err
	}

	client := pb.NewGramophileEServiceClient(conn)
	_, err = client.SetIntent(ctx, &pb.SetIntentRequest{
		InstanceId: iid,
		Intent: &pb.Intent{
			Weight: float32(weight),
		},
	})
	return err
}
