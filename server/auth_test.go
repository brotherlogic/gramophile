package server

import (
	"testing"

	pb "github.com/brotherlogic/gramophile/proto"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestMovingConfigAccess(t *testing.T) {
	// 1. Verify Standard user cannot access Beta features
	err := CheckAccess(pb.UserConfig_USER_LEVEL_STANDARD, &pb.MovingConfig{})
	if err == nil {
		t.Fatalf("Standard user should not have access to MovingConfig")
	}
	if status.Code(err) != codes.PermissionDenied {
		t.Errorf("Standard user error code = %v, want %v (err=%v)", status.Code(err), codes.PermissionDenied, err)
	}

	// 2. Verify Beta user can access Beta features
	err = CheckAccess(pb.UserConfig_USER_LEVEL_BETA, &pb.MovingConfig{})
	if err != nil {
		t.Errorf("Beta user should have access to MovingConfig: %v", err)
	}

	// 3. Verify Omnipotent user can access Beta features
	err = CheckAccess(pb.UserConfig_USER_LEVEL_OMNIPOTENT, &pb.MovingConfig{})
	if err != nil {
		t.Errorf("Omnipotent user should have access to MovingConfig: %v", err)
	}
}

func TestStandardConfigAccess(t *testing.T) {
	configs := []struct {
		name string
		cfg  interface{}
	}{
		{"CleaningConfig", &pb.CleaningConfig{}},
		{"ListenConfig", &pb.ListenConfig{}},
		{"WidthConfig", &pb.WidthConfig{}},
		{"OrganisationConfig", &pb.OrganisationConfig{}},
		{"WeightConfig", &pb.WeightConfig{}},
		{"GoalFolderConfig", &pb.GoalFolderConfig{}},
		{"SleeveConfig", &pb.SleeveConfig{}},
		{"ArrivedConfig", &pb.ArrivedConfig{}},
		{"SaleConfig", &pb.SaleConfig{}},
		{"KeepConfig", &pb.KeepConfig{}},
		{"WantsConfig", &pb.WantsConfig{}},
		{"PrintMoveConfig", &pb.PrintMoveConfig{}},
		{"MintUpConfig", &pb.MintUpConfig{}},
		{"WantslistConfig", &pb.WantslistConfig{}},
		{"ScoreConfig", &pb.ScoreConfig{}},
		{"ClassificationConfig", &pb.ClassificationConfig{}},
		{"AddConfig", &pb.AddConfig{}},
		{"UserConfig", &pb.UserConfig{}},
	}

	for _, tc := range configs {
		t.Run(tc.name, func(t *testing.T) {
			if err := CheckAccess(pb.UserConfig_USER_LEVEL_STANDARD, tc.cfg); err != nil {
				t.Errorf("Standard user should have access to %s: %v", tc.name, err)
			}
		})
	}
}

func TestUnknownConfigDenyByDefault(t *testing.T) {
	unknown := struct{}{}

	for _, lvl := range []pb.UserConfig_UserLevel{
		pb.UserConfig_USER_LEVEL_STANDARD,
		pb.UserConfig_USER_LEVEL_BETA,
	} {
		err := CheckAccess(lvl, unknown)
		if err == nil {
			t.Fatalf("expected error for unknown config with user level %v, got nil", lvl)
		}
		if status.Code(err) != codes.PermissionDenied {
			t.Errorf("user level %v error code = %v, want %v (err=%v)", lvl, status.Code(err), codes.PermissionDenied, err)
		}
	}

	if err := CheckAccess(pb.UserConfig_USER_LEVEL_OMNIPOTENT, unknown); err != nil {
		t.Errorf("Omnipotent user should have access to unknown config: %v", err)
	}
}
