package common

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLoadGameModel(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "model.yaml")
	data := GameData{
		Logo: "logo.jpg",
	}
	bytes, _ := yaml.Marshal(data)
	os.WriteFile(path, bytes, 0644)

	log, _ := mockLogger()
	result := LoadGameModel(path, "label", false, log)
	if result.Logo != "logo.jpg" {
		t.Errorf("LoadGameModel failed to load logo")
	}
}

func TestFilterDevices(t *testing.T) {
	// Setup
	config := &Config{
		Devices: Devices{
			Index: DeviceMap{
				"d1": DeviceInputs{"i1": InputData{}},
				"d2": DeviceInputs{"i2": InputData{}},
			},
		},
		DebugOutput: true,
	}
	log, _ := mockLogger()
	
	// Case 1: Select both (d2 explicitly, d1 via neededDevices logic inside calling code usually - wait, logic is:
	// "Filter for only the device groups we're interested in"
	// loop over keys of neededDevices. check if in config.
	
	needed := make(Set)
	needed["d1"] = true
	needed["d3"] = true // Missing one
	
	filtered := FilterDevices(needed, config, log)
	
	if _, ok := filtered["d1"]; !ok {
		t.Error("d1 should be present")
	}
	if _, ok := filtered["d2"]; ok {
		t.Error("d2 should not be present (not in needed)")
	}
	if _, ok := filtered["d3"]; ok {
		t.Error("d3 should not be present (not in config)")
	}
}

func TestGenerateContextColours(t *testing.T) {
	config := &Config{
		AlternateColours: []string{"c1", "c2"},
	}
	contexts := make(ContextToColours)
	contexts["A"] = ""
	contexts["B"] = ""
	contexts["C"] = ""
	
	GenerateContextColours(contexts, config)
	
	// keys sorted: A, B, C
	// A -> c1 (i=0 -> 1)
	// B -> c2 (i=1 -> 2)
	// C -> c1 (i=2 -> 0 -> 1)
	
	if contexts["A"] != "c1" || contexts["B"] != "c2" || contexts["C"] != "c1" {
		t.Errorf("Unexpected colours: %v", contexts)
	}
}

func TestPopulateImageOverlays(t *testing.T) {
	// Complex Setup
	log, _ := mockLogger()
	
	// Config
	config := &Config{
		Devices: Devices{
			Index: DeviceMap{
				"d1": DeviceInputs{
					"btn1": InputData{X: 10, Y: 10},
					"btn2": InputData{X: 0, Y: 0}, // Invalid location
				},
			},
			ImageMap: ImageMap{
				"d1": "d1.jpg",
			},
		},
	}
	
	needed := make(Set)
	needed["d1"] = true
	
	// Game Binds
	binds := make(GameBindsByProfile)
	profile := "Default"
	binds[profile] = make(GameDeviceContextActions)
	
	// Context
	binds[profile]["d1"] = make(GameContextActions)
	binds[profile]["d1"]["ctx1"] = make(GameActions)
	
	// Actions
	// 1. Success
	binds[profile]["d1"]["ctx1"]["action1"] = []string{"input1", ""}
	// 2. Button 2 (invalid loc)
	binds[profile]["d1"]["ctx1"]["action2"] = []string{"input2", ""}
	// 3. Unknown button (via matchFunc)
	binds[profile]["d1"]["ctx1"]["action3"] = []string{"input3", ""}

	gameData := GameData{
		InputLabels: map[string]string{
			"action1": "Start",
		},
		InputMap: make(DeviceInputTypeMapping),
	}
	
	// MatchFunc
	matchFunc := func(deviceName string, actionData GameInput,
		deviceInputs DeviceInputs, gameInputMap InputTypeMapping, log *Logger) (GameInput, string) {
		
		input := actionData[InputPrimary]
		if input == "input1" {
			return []string{"btn1"}, "FoundBtn1"
		}
		if input == "input2" {
			return []string{"btn2"}, "FoundBtn2"
		}
		if input == "input3" {
			return []string{"btn3"}, "FoundBtn3" // btn3 implies missing in deviceInputs
		}
		return []string{}, ""
	}
	
	overlays := PopulateImageOverlays(needed, config, log, binds, gameData, matchFunc)
	
	// Verify
	imgOverlays := overlays[profile]["d1.jpg"]
	if imgOverlays == nil {
		t.Fatal("No overlays for d1.jpg")
	}
	
	// Check action1 -> btn1
	key := "d1:btn1"
	od, ok := imgOverlays[key]
	if !ok {
		t.Error("Overlay for btn1 missing")
	}
	if len(od.ContextToTexts["ctx1"]) == 0 || od.ContextToTexts["ctx1"][0] != "Start" {
		t.Errorf("Incorrect text for btn1: %v", od.ContextToTexts)
	}
	
	// Check action2 -> btn2 (should be skipped/logged error due to 0,0 location)
	key2 := "d1:btn2"
	if _, ok := imgOverlays[key2]; ok {
		t.Error("Overlay for btn2 should be missing (location 0,0)")
	}
	
	// Check action3 -> btn3 (should be skipped/logged error due to missing input)
	key3 := "d1:btn3"
	if _, ok := imgOverlays[key3]; ok {
		t.Error("Overlay for btn3 should be missing (unknown input)")
	}
	
	// Test Concatenation (Secondary overlay on same button)
	// We need to simulate adding another action to btn1
	// Let's call GenerateImageOverlays directly for this or modify mocks. 
	// Easier to add to binds above but iterating map order is undefined.
	
	// Let's check GenerateImageOverlays directly for concat logic
	
	// Test GenerateImageOverlays directly for label fallback
	log2, _ := mockLogger()
	existing := make(OverlaysByImage)
	inputData := InputData{X: 10, Y: 10}
	
	// First call
	GenerateImageOverlays(existing, "btn_x", inputData, gameData, "UnknownAction", "ctxA", "devX", "imgX.jpg", "label", log2)
	
	// Should use "UnknownAction" as text since not in InputLabels
	odX := existing["imgX.jpg"]["devX:btn_x"]
	if odX.ContextToTexts["ctxA"][0] != "UnknownAction" {
		t.Errorf("Expected UnknownAction, got %s", odX.ContextToTexts["ctxA"][0])
	}
	
	// Second call - append
	GenerateImageOverlays(existing, "btn_x", inputData, gameData, "action1", "ctxA", "devX", "imgX.jpg", "label", log2)
	// action1 maps to "Start" in gameData above
	
	texts := existing["imgX.jpg"]["devX:btn_x"].ContextToTexts["ctxA"]
	if len(texts) != 2 {
		t.Errorf("Expected 2 texts, got %d", len(texts))
	}
	// "Start", "UnknownAction" sorted -> Start, UnknownAction? S < U.
	sort.Strings(texts)
	if texts[0] != "Start" || texts[1] != "UnknownAction" {
		t.Errorf("Unexpected text order: %v", texts)
	}
}

func TestPopulateImageOverlays_EmptySecondaryInput(t *testing.T) {
	// Test that empty secondary input is skipped (line 87-90)
	log := NewLog()
	
	config := &Config{
		Devices: Devices{
			Index: DeviceMap{
				"d1": DeviceInputs{
					"btn1": InputData{X: 10, Y: 10, W: 50, H: 30},
				},
			},
			ImageMap: ImageMap{
				"d1": "d1.jpg",
			},
		},
	}
	
	needed := make(Set)
	needed["d1"] = true
	
	binds := make(GameBindsByProfile)
	profile := "Default"
	binds[profile] = make(GameDeviceContextActions)
	binds[profile]["d1"] = make(GameContextActions)
	binds[profile]["d1"]["ctx1"] = make(GameActions)
	binds[profile]["d1"]["ctx1"]["action1"] = []string{"input1", ""} // Primary and empty secondary
	
	gameData := GameData{
		InputLabels: map[string]string{
			"action1": "Action 1",
		},
		InputMap: make(DeviceInputTypeMapping),
	}
	
	// MatchFunc returns both primary and empty secondary to trigger the skip
	matchFunc := func(deviceName string, actionData GameInput,
		deviceInputs DeviceInputs, gameInputMap InputTypeMapping, log *Logger) (GameInput, string) {
		// Return both primary (btn1) and empty secondary
		return []string{"btn1", ""}, "TestLabel"
	}
	
	overlays := PopulateImageOverlays(needed, config, log, binds, gameData, matchFunc)
	
	// Should only have btn1, secondary empty input should be skipped
	imgOverlays := overlays[profile]["d1.jpg"]
	if imgOverlays == nil {
		t.Fatal("Expected overlays for d1.jpg")
	}
	
	if _, ok := imgOverlays["d1:btn1"]; !ok {
		t.Error("Expected overlay for btn1")
	}
	
	// Verify no error for empty secondary (it's expected, not an error)
	for _, entry := range log.Entries {
		if entry.IsError && entry.Msg == "TestLabel unknown input to lookup  for device d1" {
			t.Error("Should not log error for empty secondary input")
		}
	}
}

func TestGenerateImageOverlays_NewOverlayForExistingImage(t *testing.T) {
	// Test adding a new device:input to an existing image (line 143-145)
	log := NewLog()
	
	gameData := GameData{
		InputLabels: map[string]string{
			"action1": "Action 1",
			"action2": "Action 2",
		},
	}
	
	existing := make(OverlaysByImage)
	inputData1 := InputData{X: 10, Y: 10, W: 50, H: 30}
	inputData2 := InputData{X: 100, Y: 100, W: 50, H: 30}
	
	// First call - creates image entry
	GenerateImageOverlays(existing, "btn1", inputData1, gameData, "action1", "ctx1", "dev1", "shared.jpg", "label", log)
	
	// Second call - same image, different device:input (triggers line 143-145)
	GenerateImageOverlays(existing, "btn2", inputData2, gameData, "action2", "ctx1", "dev1", "shared.jpg", "label", log)
	
	// Verify both overlays exist on the same image
	imgOverlays := existing["shared.jpg"]
	if imgOverlays == nil {
		t.Fatal("Expected overlays for shared.jpg")
	}
	
	if _, ok := imgOverlays["dev1:btn1"]; !ok {
		t.Error("Expected overlay for btn1")
	}
	if _, ok := imgOverlays["dev1:btn2"]; !ok {
		t.Error("Expected overlay for btn2")
	}
	
	// Verify they have correct texts
	if imgOverlays["dev1:btn1"].ContextToTexts["ctx1"][0] != "Action 1" {
		t.Errorf("Wrong text for btn1: %v", imgOverlays["dev1:btn1"].ContextToTexts)
	}
	if imgOverlays["dev1:btn2"].ContextToTexts["ctx1"][0] != "Action 2" {
		t.Errorf("Wrong text for btn2: %v", imgOverlays["dev1:btn2"].ContextToTexts)
	}
}

func TestPopulateImageOverlays_UnknownInputDoesNotLogDuplicateZeroLocation(t *testing.T) {
	log := NewLog()
	config := &Config{
		Devices: Devices{
			Index: DeviceMap{
				"d1": DeviceInputs{
					"btn1": InputData{X: 10, Y: 10, W: 50, H: 30},
				},
			},
			ImageMap: ImageMap{"d1": "d1.jpg"},
		},
	}

	needed := Set{"d1": true}
	binds := GameBindsByProfile{
		ProfileDefault: GameDeviceContextActions{
			"d1": GameContextActions{
				"ctx1": GameActions{
					"action1": GameInput{"missing", ""},
				},
			},
		},
	}
	gameData := GameData{
		InputLabels: map[string]string{"action1": "Action 1"},
		InputMap:    make(DeviceInputTypeMapping),
	}
	matchFunc := func(deviceName string, actionData GameInput,
		deviceInputs DeviceInputs, gameInputMap InputTypeMapping, log *Logger) (GameInput, string) {
		return GameInput{"missing"}, "TestLabel"
	}

	PopulateImageOverlays(needed, config, log, binds, gameData, matchFunc)

	if len(log.Entries) != 1 {
		t.Fatalf("expected exactly 1 error log for unknown input (no duplicate 0,0 log), got %d: %+v", len(log.Entries), log.Entries)
	}
}
