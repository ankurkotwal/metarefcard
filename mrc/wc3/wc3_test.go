package wc3

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ankurkotwal/metarefcard/mrc/common"
)

func loadTestMRCConfig(t *testing.T) *common.Config {
	t.Helper()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}
	if err := os.Chdir(repoRoot); err != nil {
		t.Fatalf("chdir repo root: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	log := common.NewLog()
	log.FatalFunc = func(format string, v ...interface{}) {
		t.Fatalf(format, v...)
	}

	var cfg common.Config
	common.LoadYaml("config/config.yaml", &cfg, "Config", log)
	common.LoadDevicesInfo(cfg.DevicesFile, &cfg.Devices, log)
	return &cfg
}

func TestGetPresets(t *testing.T) {
	_ = loadTestMRCConfig(t)
	log := common.NewLog()
	log.FatalFunc = func(format string, v ...interface{}) {
		t.Fatalf(format, v...)
	}

	presets := GetPresets(log)
	if len(presets) == 0 {
		t.Fatal("expected at least one WC3 preset")
	}

	// Verify GetPresets returns a defensive copy that callers cannot corrupt.
	origID := presets[0].ID
	presets[0].ID = "mutated"
	presetsAgain := GetPresets(log)
	if presetsAgain[0].ID != origID {
		t.Fatalf("GetPresets returned shared slice; mutation leaked (%q != %q)", presetsAgain[0].ID, origID)
	}
	presets[0].ID = origID

	seen := make(map[string]bool)
	for _, p := range presets {
		if p.ID == "" || p.Label == "" || p.Device == "" || p.Scheme == "" {
			t.Errorf("incomplete preset entry: %+v", p)
		}
		if seen[p.ID] {
			t.Errorf("duplicate preset ID: %s", p.ID)
		}
		seen[p.ID] = true
	}
}

func TestAllPresets_BuildAndRender(t *testing.T) {
	mrcCfg := loadTestMRCConfig(t)
	log := common.NewLog()
	log.FatalFunc = func(format string, v ...interface{}) {
		t.Fatalf(format, v...)
	}

	presets := GetPresets(log)
	outputDir := os.Getenv("WC3_TEST_OUTPUT_DIR")
	if outputDir != "" {
		if err := os.MkdirAll(outputDir, 0755); err != nil {
			t.Fatalf("failed to create WC3_TEST_OUTPUT_DIR: %v", err)
		}
	}

	for _, preset := range presets {
		preset := preset
		t.Run(preset.ID, func(t *testing.T) {
			runLog := common.NewLog()
			runLog.FatalFunc = func(format string, v ...interface{}) {
				t.Fatalf(format, v...)
			}

			overlays, contexts, logo, err := BuildOverlays(preset.ID, mrcCfg, runLog)
			if err != nil {
				t.Fatalf("BuildOverlays(%q) failed: %v", preset.ID, err)
			}
			if logo != "wc3" {
				t.Errorf("expected logo 'wc3', got %q", logo)
			}
			if len(contexts) == 0 {
				t.Errorf("expected non-empty contexts for preset %q", preset.ID)
			}
			for _, entry := range runLog.Entries {
				if entry.IsError {
					t.Errorf("unexpected error log for preset %q: %s", preset.ID, entry.Msg)
				}
			}

			files, totalBytes := common.GenerateImages(overlays, contexts, logo, mrcCfg, runLog)
			if len(files) != 1 || totalBytes == 0 {
				t.Fatalf("GenerateImages(%q) produced files=%d bytes=%d", preset.ID, len(files), totalBytes)
			}
			for _, entry := range runLog.Entries {
				if entry.IsError {
					t.Errorf("GenerateImages logged error for preset %q: %s", preset.ID, entry.Msg)
				}
			}

			if outputDir != "" {
				outPath := filepath.Join(outputDir, "wc3_"+preset.ID+".jpg")
				if err := os.WriteFile(outPath, files[0].Bytes(), 0644); err != nil {
					t.Errorf("failed writing %s: %v", outPath, err)
				}
			}
		})
	}
}

func TestBuildOverlays_Errors(t *testing.T) {
	mrcCfg := loadTestMRCConfig(t)

	t.Run("unknown preset", func(t *testing.T) {
		log := common.NewLog()
		_, _, _, err := BuildOverlays("nonexistent_controller", mrcCfg, log)
		if err == nil {
			t.Error("expected error for unknown preset")
		}
	})

	t.Run("unknown scheme", func(t *testing.T) {
		tmpFile := filepath.Join(t.TempDir(), "wc3_bad_scheme.yaml")
		content := "Logo: wc3\nPresets:\n  - id: bad\n    label: Bad\n    device: GamePad\n    scheme: missing\nSchemes: {}\n"
		if err := os.WriteFile(tmpFile, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		log := common.NewLog()
		_, _, _, err := BuildOverlaysFromFile(tmpFile, "bad", mrcCfg, log)
		if err == nil {
			t.Error("expected error for unknown scheme")
		}
	})

	t.Run("unknown device", func(t *testing.T) {
		tmpFile := filepath.Join(t.TempDir(), "wc3_bad_dev.yaml")
		content := "Logo: wc3\nPresets:\n  - id: bad\n    label: Bad\n    device: UnknownDeviceXYZ\n    scheme: s1\nSchemes:\n  s1:\n    Space:\n      A: [Fire]\n"
		if err := os.WriteFile(tmpFile, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		log := common.NewLog()
		_, _, _, err := BuildOverlaysFromFile(tmpFile, "bad", mrcCfg, log)
		if err == nil {
			t.Error("expected error for unknown device")
		}
	})

	t.Run("missing image mapping", func(t *testing.T) {
		tmpFile := filepath.Join(t.TempDir(), "wc3_no_img.yaml")
		content := "Logo: wc3\nPresets:\n  - id: noimg\n    label: NoImg\n    device: NoImgDev\n    scheme: s1\nSchemes:\n  s1:\n    Space:\n      A: [Fire]\n"
		if err := os.WriteFile(tmpFile, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		cfgCopy := *mrcCfg
		cfgCopy.Devices.Index = common.DeviceMap{
			"NoImgDev": common.DeviceInputs{"A": {X: 10, Y: 10, W: 50, H: 50}},
		}
		cfgCopy.Devices.ImageMap = common.ImageMap{}
		log := common.NewLog()
		_, _, _, err := BuildOverlaysFromFile(tmpFile, "noimg", &cfgCopy, log)
		if err == nil {
			t.Error("expected error for missing image mapping")
		}
	})

	t.Run("unknown and invalid inputs logged", func(t *testing.T) {
		tmpFile := filepath.Join(t.TempDir(), "wc3_bad_inputs.yaml")
		content := "Logo: wc3\nPresets:\n  - id: badin\n    label: BadIn\n    device: TestDev\n    scheme: s1\nSchemes:\n  s1:\n    Space:\n      MissingBtn: [Fire]\n      InvalidBtn: [Jump]\n      ZeroSizeBtn: [Boost]\n      ValidBtn: [Roll]\n"
		if err := os.WriteFile(tmpFile, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		cfgCopy := *mrcCfg
		cfgCopy.Devices.Index = common.DeviceMap{
			"TestDev": common.DeviceInputs{
				"InvalidBtn":  {X: -1, Y: -1, W: 50, H: 50},
				"ZeroSizeBtn": {X: 100, Y: 100, W: 0, H: 50},
				"ValidBtn":    {X: 100, Y: 100, W: 200, H: 50},
			},
		}
		cfgCopy.Devices.ImageMap = common.ImageMap{"TestDev": "xbox"}
		log := common.NewLog()
		overlays, _, _, err := BuildOverlaysFromFile(tmpFile, "badin", &cfgCopy, log)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(overlays[common.ProfileDefault]["xbox"]) != 1 {
			t.Errorf("expected 1 valid overlay, got %d", len(overlays[common.ProfileDefault]["xbox"]))
		}
		errCount := 0
		for _, e := range log.Entries {
			if e.IsError {
				errCount++
			}
		}
		if errCount != 3 {
			t.Errorf("expected 3 error logs for missing/invalid inputs, got %d", errCount)
		}
	})
}
