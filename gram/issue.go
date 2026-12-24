package main

import (
	"context"
	"fmt"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
)

func GetGetIssue() *CLIModule {
	return &CLIModule{
		Command:      "issue",
		Help:         "Get a record with an issue",
		Experimental: true,
		Execute:      executeGetIssue,
	}
}

func executeGetIssue(ctx context.Context, args []string) error {

	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	client := pb.NewGramophileEServiceClient(conn)
	records, err := client.GetRecord(ctx, &pb.GetRecordRequest{
		Request: &pb.GetRecordRequest_GetRecordWithIssue{},
	})
	if err != nil {
		return err
	}

	for _, record := range records.GetRecords() {
		fmt.Printf("%v has: %v\n", record.GetRecord().GetRelease().GetId(), record.GetRecord().GetIssues())
		fmt.Printf("%v\n", record.GetRecord())
	}
	return nil
}
