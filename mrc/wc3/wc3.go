package wc3

import (
	"fmt"
	"sort"
	"sync"

	"github.com/ankurkotwal/metarefcard/mrc/common"
)

const configFile = "config/wc3.yaml"

var (
	defaultConfigOnce sync.Once
	defaultConfig     Config

	// semanticColours pins legend colours so wc3.html stays consistent even for
	// schemes (like joysticks) that omit LB Modifier or Nav Map contexts.
	semanticColours = map[string]int{
		"1. Space Flight": 0, // Blue
		"2. LB Modifier":  1, // Red
		"3. Nav Map":      2, // Orange
		"4. On the Ship":  3, // Green
	}
)

// Preset describes a selectable pre-built controller scheme for Wing Commander III.
type Preset struct {
	ID     string `yaml:"id"`
	Label  string `yaml:"label"`
	Device string `yaml:"device"`
	Scheme string `yaml:"scheme"`
}

// SchemeConfig maps context -> device input key -> list of action labels.
type SchemeConfig map[string]map[string][]string

// Config holds the Wing Commander III pre-built controller schemes.
type Config struct {
	Logo    string                  `yaml:"Logo"`
	Presets []Preset                `yaml:"Presets"`
	Schemes map[string]SchemeConfig `yaml:"Schemes"`
}

// LoadConfig loads the Wing Commander III preset configuration from disk.
func LoadConfig(filename string, log *common.Logger) Config {
	var cfg Config
	common.LoadYaml(filename, &cfg, "WC3", log)
	return cfg
}

func getDefaultConfig(log *common.Logger) Config {
	defaultConfigOnce.Do(func() {
		defaultConfig = LoadConfig(configFile, log)
	})
	return defaultConfig
}

// GetPresets loads and returns a copy of the ordered list of pre-built controller presets.
func GetPresets(log *common.Logger) []Preset {
	presets := getDefaultConfig(log).Presets
	return append([]Preset(nil), presets...)
}

// BuildOverlays constructs the image overlays and context colour map for the
// selected preset ID.
func BuildOverlays(presetID string, mrcConfig *common.Config, log *common.Logger) (common.OverlaysByProfile, common.ContextToColours, string, error) {
	return buildOverlaysFromConfig(getDefaultConfig(log), presetID, mrcConfig, log)
}

// BuildOverlaysFromFile builds image overlays from a specific WC3 YAML config file.
func BuildOverlaysFromFile(filename string, presetID string, mrcConfig *common.Config, log *common.Logger) (common.OverlaysByProfile, common.ContextToColours, string, error) {
	return buildOverlaysFromConfig(LoadConfig(filename, log), presetID, mrcConfig, log)
}

func buildOverlaysFromConfig(wc3Cfg Config, presetID string, mrcConfig *common.Config, log *common.Logger) (common.OverlaysByProfile, common.ContextToColours, string, error) {

	var selected *Preset
	for i := range wc3Cfg.Presets {
		if wc3Cfg.Presets[i].ID == presetID {
			selected = &wc3Cfg.Presets[i]
			break
		}
	}
	if selected == nil {
		err := fmt.Errorf("unknown Wing Commander III controller preset %q", presetID)
		log.Err("%s", err.Error())
		return nil, nil, wc3Cfg.Logo, err
	}

	scheme, ok := wc3Cfg.Schemes[selected.Scheme]
	if !ok {
		err := fmt.Errorf("scheme %q not found for preset %q", selected.Scheme, selected.ID)
		log.Err("%s", err.Error())
		return nil, nil, wc3Cfg.Logo, err
	}

	deviceInputs, ok := mrcConfig.Devices.Index[selected.Device]
	if !ok {
		err := fmt.Errorf("device %q not found in device config", selected.Device)
		log.Err("%s", err.Error())
		return nil, nil, wc3Cfg.Logo, err
	}

	imageName, ok := mrcConfig.Devices.ImageMap[selected.Device]
	if !ok {
		err := fmt.Errorf("image mapping not found for device %q", selected.Device)
		log.Err("%s", err.Error())
		return nil, nil, wc3Cfg.Logo, err
	}

	contexts := make(common.ContextToColours)
	for ctx := range scheme {
		contexts[ctx] = ""
	}
	common.GenerateContextColours(contexts, mrcConfig)
	for ctx := range contexts {
		if idx, ok := semanticColours[ctx]; ok && idx < len(mrcConfig.AlternateColours) {
			contexts[ctx] = mrcConfig.AlternateColours[idx]
		}
	}

	overlaysForImage := make(map[string]common.OverlayData)

	// Sort contexts and inputs for deterministic output.
	contextKeys := make([]string, 0, len(scheme))
	for ctx := range scheme {
		contextKeys = append(contextKeys, ctx)
	}
	sort.Strings(contextKeys)

	for _, ctx := range contextKeys {
		inputMap := scheme[ctx]
		inputKeys := make([]string, 0, len(inputMap))
		for k := range inputMap {
			inputKeys = append(inputKeys, k)
		}
		sort.Strings(inputKeys)

		for _, inputKey := range inputKeys {
			inputData, found := deviceInputs[inputKey]
			if !found {
				log.Err("wc3 unknown input %q for device %q", inputKey, selected.Device)
				continue
			}
			if inputData.X == -1 || inputData.Y == -1 || (inputData.X == 0 && inputData.Y == 0) ||
				inputData.W <= 0 || inputData.H <= 0 {
				log.Err("wc3 invalid location for input %q on device %q: %+v", inputKey, selected.Device, inputData)
				continue
			}

			labels := append([]string(nil), inputMap[inputKey]...)
			deviceAndInput := fmt.Sprintf("%s:%s", selected.Device, inputKey)

			existing, exists := overlaysForImage[deviceAndInput]
			if !exists {
				existing = common.OverlayData{
					ContextToTexts: make(map[string][]string),
					PosAndSize:     inputData,
				}
			}
			existing.ContextToTexts[ctx] = append(existing.ContextToTexts[ctx], labels...)
			overlaysForImage[deviceAndInput] = existing
		}
	}

	overlaysByProfile := common.OverlaysByProfile{
		common.ProfileDefault: common.OverlaysByImage{
			imageName: overlaysForImage,
		},
	}

	return overlaysByProfile, contexts, wc3Cfg.Logo, nil
}
