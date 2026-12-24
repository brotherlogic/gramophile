package main

import (
	"context"
	"fmt"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
)

func GetGetSats() *CLIModule {
	return &CLIModule{
		Command:      "stats",
		Help:         "Get collection stats",
		Experimental: true,
		Execute:      executeGetStats,
	}
}

func executeGetStats(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	client := pb.NewGramophileEServiceClient(conn)
	stats, err := client.GetStats(ctx, &pb.GetStatsRequest{})
	if err != nil {
		return err
	}

	fmt.Printf("Stats %v\n", stats.GetSaleStats().GetOldestLow())
	return nil
}
