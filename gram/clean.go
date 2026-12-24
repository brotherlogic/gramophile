package main

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
)

func GetClean() *CLIModule {
	return &CLIModule{
		Command:      "clean",
		Help:         "Clean items",
		Experimental: true,
		Execute:      executeClean,
	}
}

func executeClean(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	iid, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return err
	}

	t := time.Now()

	if len(args) == 2 {
		if strings.Contains(args[1], "-") {
			t, err = time.Parse("2006-01-02", args[1])
			if err != nil {
				return err
			}
		} else {
			tu, err := strconv.ParseInt(args[1], 10, 64)
			if err != nil {
				return err
			}
			t = time.Unix(0, tu)
		}
	}

	client := pb.NewGramophileEServiceClient(conn)
	log.Printf("Setting: %v", t)
	_, err = client.SetIntent(ctx, &pb.SetIntentRequest{
		InstanceId: iid,
		Intent: &pb.Intent{
			CleanTime: t.UnixNano(),
		},
	})
	return err
}
