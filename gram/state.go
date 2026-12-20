package main

import (
	"context"
	"fmt"
	"time"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
)

func GetGetSate() *CLIModule {
	return &CLIModule{
		Command: "state",
		Help:    "Get the current state of the system",
		Execute: executeGetState,
	}
}

func executeGetState(ctx context.Context, args []string) error {
	conn, _, err := gramclient.NewClient()
	if err != nil {
		return err
	}
	defer conn.Close()

	client := pb.NewGramophileEServiceClient(conn)
	state, err := client.GetState(ctx, &pb.GetStateRequest{})
	if err != nil {
		return err
	}

	fmt.Printf("User last updated: %v (%v folders) \n", time.Unix(0, state.GetLastUserRefresh()), state.GetFolderCount())
	fmt.Printf("Sales last updated: %v\n", time.Unix(0, state.GetLastSaleRefresh()))
	fmt.Printf("Config last udpate: %v [%v]\n", time.Unix(0, state.GetLastConfigUpdate()), state.ConfigHash)
	fmt.Printf("Collection last synced: %v\n", time.Unix(0, state.GetLastCollectionSync()))
	fmt.Printf("Wants last synced: %v\n", time.Unix(0, state.GetLastWantSync()))
	fmt.Printf("Wantlists last sycned: %v\n", time.Unix(0, state.GetLastWantlistSync()))
	fmt.Printf("\n%v records in collection (%v are marked bad)\n", state.GetCollectionSize(), state.GetCollectionMisses())
	return nil
}
