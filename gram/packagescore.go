package main

import (
	"context"
	"strconv"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	protov2 "google.golang.org/protobuf/proto"
)

func GetPackageScore() *CLIModule {
	return &CLIModule{
		Command:      "packagescore",
		Help:         "Assign package score to a release",
		Experimental: true,
		Execute:      executePackageScore,
	}
}

func runPackageScore(ctx context.Context, client pb.GramophileEServiceClient, args []string) error {
	if len(args) < 2 {
		return status.Errorf(codes.InvalidArgument, "usage: gram packagescore <iid> <-1-5>")
	}

	iid, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return err
	}

	score, err := strconv.ParseInt(args[1], 10, 32)
	if err != nil {
		return err
	}

	if score < -1 || score > 5 {
		return status.Errorf(codes.InvalidArgument, "package score must be between -1 and 5, got %d", score)
	}

	_, err = client.SetIntent(ctx, &pb.SetIntentRequest{
		InstanceId: iid,
		Intent: &pb.Intent{
			PackageScore: protov2.Int32(int32(score)),
		},
	})
	return err
}

func executePackageScore(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	client := pb.NewGramophileEServiceClient(conn)
	return runPackageScore(ctx, client, args)
}
