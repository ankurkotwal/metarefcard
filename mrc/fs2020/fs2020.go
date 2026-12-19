package fs2020

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"sync"

	"github.com/ankurkotwal/metarefcard/mrc/common"
)

var firstInit sync.Once
var sharedRegexes fs2020Regexes
var sharedGameData common.GameData

// XMLTokenReader interface for XML decoding - allows injection for testing
type XMLTokenReader interface {
	Token() (xml.Token, error)
}

// xmlDecoderFactory creates an XMLTokenReader from bytes (can be replaced in tests)
var xmlDecoderFactory = func(data []byte) XMLTokenReader {
	return xml.NewDecoder(bytes.NewReader(data))
}

const (
	label = "fs2020"
	desc  = "Flight Simulator 2020 input configs"
)

// GetGameInfo returns the info needed to fit into MetaRefCard
// Returns:
//   - Game label / name
//   - User friendly command line description
//   - Func handler for incoming request
//   - Func that matches the game input format to MRC's model
func GetGameInfo() (string, string, common.FuncRequestHandler, common.FuncMatchGameInputToModel) {
	return label, desc, handleRequest, matchGameInputToModel
}

// handleRequest services the request to load files
func handleRequest(files [][]byte, config *common.Config, log *common.Logger) (common.GameData,
	common.GameBindsByProfile, common.Set, common.ContextToColours, string) {
	firstInit.Do(func() {
		sharedGameData = common.LoadGameModel("config/fs2020.yaml",
			"FS2020 Data", config.DebugOutput, log)
		sharedRegexes.Button = regexp.MustCompile(sharedGameData.Regexes["Button"])
		sharedRegexes.Axis = regexp.MustCompile(sharedGameData.Regexes["Axis"])
		sharedRegexes.Pov = regexp.MustCompile(sharedGameData.Regexes["Pov"])
		sharedRegexes.Rotation = regexp.MustCompile(sharedGameData.Regexes["Rotation"])
		sharedRegexes.Slider = regexp.MustCompile(sharedGameData.Regexes["Slider"])
	})
	gameBinds, gameDevices, gameContextsToColours := loadInputFiles(files, config.Devices.DeviceToShortNameMap,
		log, config.DebugOutput, config.VerboseOutput)
	common.GenerateContextColours(gameContextsToColours, config)
	return sharedGameData, gameBinds, gameDevices, gameContextsToColours, sharedGameData.Logo
}

// Load the game config files (provided by user)
func loadInputFiles(files [][]byte, deviceShortNameMap common.DeviceNameFullToShort,
	log *common.Logger, debugOutput bool, verboseOutput bool) (common.GameBindsByProfile,
	common.Set, common.ContextToColours) {

	gameBinds := make(common.GameBindsByProfile)
	defaultProfile := common.ProfileDefault
	gameBinds[defaultProfile] = make(common.GameDeviceContextActions)
	neededDevices := make(common.Set)
	contextsToColours := make(common.ContextToColours)

	// XML state variables
	var currentContext common.GameActions
	var contextActions common.GameContextActions
	currentAction := make(common.GameInput, common.NumInputs)
	currentKeyType := keyUnknown
	var currentProfile *string

	for idx, file := range files {
		_ = idx
		currentProfile = &defaultProfile
		decoder := xmlDecoderFactory(file)
		skipToNextFile := false
		for {
			if skipToNextFile {
				// Condition is set when something is wrong with this file
				break
			}
			token, err := decoder.Token()
			if token == nil || err == io.EOF {
				// EOF means we're done.
				break
			} else if err != nil {
				log.Err("FS2020 decoding token %s in file %d", err, idx)
				break
			}

			switch ty := token.(type) {
			case xml.StartElement:
				switch ty.Name.Local {
				case "FriendlyName":
					currentProfile = nil
				case "Device":
					// Found new device
					var aDevice string
					for _, attr := range ty.Attr {
						if attr.Name.Local == "DeviceName" {
							aDevice = attr.Value
						}
					}
					var found bool
					var shortName string
					if shortName, found = deviceShortNameMap[aDevice]; !found {
						log.Err("FS2020 Unsupported device \"%s\"", aDevice)
						skipToNextFile = true
						break // Move on to next device
					}
					_, found = gameBinds[*currentProfile][shortName]
					if found {
						out, _ := json.Marshal(aDevice)
						log.Err("FS2020 duplicate device: %s", out)
						break // Move on to next device
					} else {
						if debugOutput {
							out, _ := json.Marshal(aDevice)
							log.Dbg("Info: FS2020 new device: %s", out)
						}
						contextActions = make(common.GameContextActions)
						neededDevices[shortName] = true // Add to set
						gameBinds[*currentProfile][shortName] = contextActions
						if shortName == common.DeviceMissingInfo {
							log.Err("FS2020 missing info for device '%s'",
								shortName)
						}
					}
				case "Context":
					if contextActions == nil {
						log.Err("FS2020 context found outside device")
						break
					}
					// Found new context
					var contextName string
					for _, attr := range ty.Attr {
						if attr.Name.Local == "ContextName" {
							contextName = attr.Value
							contextsToColours[contextName] = ""
							break
						}
					}
					var found bool
					currentContext, found = contextActions[contextName]
					if found {
						log.Err("FS2020 duplicate context: %s", contextName)
					} else {
						if debugOutput {
							log.Dbg("FS2020 new context: %s", contextName)
						}
						currentContext = make(common.GameActions)
						contextActions[contextName] = currentContext
					}
				case "Action":
					if currentContext == nil {
						log.Err("FS2020 action found outside context")
						break
					}
					// Found new action
					currentKeyType = keyUnknown
					var actionName string
					action := make(common.GameInput, common.NumInputs)
					for _, attr := range ty.Attr {
						if attr.Name.Local == "ActionName" {
							actionName = attr.Value
						}
					}
					var found bool
					currentAction, found = currentContext[actionName]
					if found {
						log.Err("FS2020 duplicate action: %s", actionName)
					} else {
						if debugOutput {
							log.Dbg("FS2020 new action: %s", actionName)
						}
						currentAction = action
						currentContext[actionName] = currentAction
					}
				case "Primary":
					currentKeyType = keyPrimary
				case "Secondary":
					currentKeyType = keySecondary
				case "KEY":
					if currentAction == nil {
						break
					}
					for _, attr := range ty.Attr {
						if attr.Name.Local == "Information" {
							switch currentKeyType {
							case keyPrimary:
								currentAction[common.InputPrimary] = attr.Value
							case keySecondary:
								currentAction[common.InputSecondary] = attr.Value
							}
							break
						}
					}
				}
			case xml.CharData:
				if currentProfile == nil {
					value := string([]byte(ty))
					currentProfile = &value
				}
				// Note: currentKey handling removed as it was never set to non-nil in current implementation
			case xml.EndElement:
				switch ty.Name.Local {
				case "FriendlyName":
					if currentProfile == nil || len(*currentProfile) == 0 {
						currentProfile = &defaultProfile
					}
					if gameBinds[*currentProfile] == nil {
						gameBinds[*currentProfile] = make(common.GameDeviceContextActions)
					}
				case "Device":
				case "Context":
					currentContext = nil
				case "Action":
					currentAction = nil
				case "Primary":
					currentKeyType = keyUnknown
				case "Secondary":
					currentKeyType = keyUnknown
				}
			}
		}
	}

	if verboseOutput {
		log.Dbg("%s", common.GameBindsAsString(gameBinds))
	}

	return gameBinds, neededDevices, contextsToColours
}

// matchGameInputToModel takes the game provided bindings with the device map to
// build a list of image overlays.
func matchGameInputToModel(deviceName string, actionData common.GameInput,
	deviceInputs common.DeviceInputs, gameInputMap common.InputTypeMapping,
	log *common.Logger) (common.GameInput, string) {
	inputLookups := make([]string, 0, 2)

	// First the primary input for this action
	input := matchGameInputToModelByRegex(deviceName, actionData[common.InputPrimary],
		deviceInputs, gameInputMap, log)
	if input != "" {
		inputLookups = append(inputLookups, input)
	} else {
		log.Err("FS2020 did not find primary input for %s", actionData[common.InputPrimary])
	}
	// Now the secondary input
	if len(actionData[common.InputSecondary]) > 0 {
		input := matchGameInputToModelByRegex(deviceName, actionData[common.InputSecondary],
			deviceInputs, gameInputMap, log)
		if input != "" {
			inputLookups = append(inputLookups, input)
		} else {
			log.Err("FS2020 did not find secondary input for %s",
				actionData[common.InputSecondary])
		}
	}
	return inputLookups, sharedGameData.Logo
}

// Matches an action to a device's inputs using regexes. Returns string to lookup input
func matchGameInputToModelByRegex(deviceName string, action string,
	inputs common.DeviceInputs, gameInputMap common.InputTypeMapping,
	log *common.Logger) string {
	var matches [][]string

	matches = sharedRegexes.Button.FindAllStringSubmatch(action, -1)
	if matches != nil && len(matches[0]) > 1 {
		return matches[0][1]
	}

	matches = sharedRegexes.Axis.FindAllStringSubmatch(action, -1)
	if matches != nil && len(matches[0]) > 2 {
		axis := fmt.Sprintf("%s%s", matches[0][1], matches[0][2])
		if gameInputMap != nil {
			if subAxis, found := gameInputMap["Axis"]; found {
				if substituteAxis, found := subAxis[axis]; found {
					axis = substituteAxis
				}
			}
		}
		axis = fmt.Sprintf("%sAxis", axis)
		return axis
	}
	matches = sharedRegexes.Pov.FindAllStringSubmatch(action, -1)
	if matches != nil && len(matches[0]) > 2 {
		direction := common.TitleCaser(matches[0][2])
		pov := fmt.Sprintf("POV%s%s", "1", direction)
		if len(matches[0][1]) > 0 {
			pov = fmt.Sprintf("POV%s%s", matches[0][1], direction)
		}
		return pov
	}

	matches = sharedRegexes.Rotation.FindAllStringSubmatch(action, -1)
	if matches != nil && len(matches[0]) > 1 {
		rotation := fmt.Sprintf("R%sAxis", matches[0][1])
		if input, ok := gameInputMap["Rotation"]; ok {
			// Check override
			rotation = fmt.Sprintf("%sAxis", input[matches[0][1]])
		}
		return rotation
	}

	matches = sharedRegexes.Slider.FindAllStringSubmatch(action, -1)
	if matches != nil && len(matches[0]) > 1 {
		var slider string
		if input, ok := gameInputMap["Slider"]; ok {
			slider = fmt.Sprintf("%sAxis", input[matches[0][1]])
		} else {
			log.Err("FS2020 unknown action %s for slider on device %s", action, deviceName)
			return ""
		}
		if _, ok := inputs[slider]; ok {
			return slider
		}
		log.Err("FS2020 couldn't find slider %s on device %s", slider, deviceName)
		return ""

	}
	log.Err("FS2020 could not find matching Action %s on device %s", action, deviceName)
	return ""
}

const (
	keyUnknown   = iota
	keyPrimary   = iota
	keySecondary = iota
)

type fs2020Regexes struct {
	Button   *regexp.Regexp
	Axis     *regexp.Regexp
	Pov      *regexp.Regexp
	Rotation *regexp.Regexp
	Slider   *regexp.Regexp
}
