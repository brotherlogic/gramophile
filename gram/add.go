package main

import (
	"context"
	"flag"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
)

func GetAdd() *CLIModule {
	return &CLIModule{
		Command:      "add",
		Help:         "Add item",
		Experimental: true,
		Execute:      executeAdd,
	}
}

func executeAdd(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	flgs := flag.NewFlagSet("add", flag.ExitOnError)
	id := flgs.Int64("id", -1, "Release id of the record being added")
	price := flgs.Float64("price", -1, "The price of the record")
	location := flgs.String("location", "", "The purchase location")

	err = flgs.Parse(args)
	if err != nil {
		return err
	}

	client := pb.NewGramophileEServiceClient(conn)
	_, err = client.AddRecord(ctx, &pb.AddRecordRequest{
		Id:       *id,
		Price:    int32(*price * 100),
		Location: *location,
	})
	return err
}
