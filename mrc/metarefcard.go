package mrc

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"

	"github.com/ankurkotwal/metarefcard/mrc/common"
	"github.com/ankurkotwal/metarefcard/mrc/fs2020"
	"github.com/ankurkotwal/metarefcard/mrc/sws"
	"github.com/ankurkotwal/metarefcard/mrc/wc3"
	"github.com/gin-contrib/pprof"
	"github.com/gin-gonic/gin"
)

var config *common.Config

// GameInfo is the info needed to fit into MetaRefCard
// Returns:
//   - Game label / name
//   - User friendly command line description
//   - Func handler for incoming request
//   - Func that matches the game input format to MRC's model
type GameInfo func() (string, string, common.FuncRequestHandler,
	common.FuncMatchGameInputToModel)

// GamesInfo returns GameInfo
var GamesInfo []GameInfo = []GameInfo{fs2020.GetGameInfo, sws.GetGameInfo}

// GetServer will run the server
func GetServer(debugMode bool, gameArgs GameToInputFiles) (*gin.Engine, string) {
	log := common.NewLog()
	// Load the configuration
	common.LoadYaml("config/config.yaml", &config, "Config", log)
	// Load the device information
	common.LoadDevicesInfo(config.DevicesFile, &config.Devices, log)

	if !debugMode {
		gin.SetMode(gin.ReleaseMode)
	}
	router := gin.Default()
	if debugMode {
		pprof.Register(router)
	}

	router.LoadHTMLGlob("resources/www/templates/*.html")
	router.StaticFile("/favicon.ico", "resources/www/static/favicon.ico")
	router.StaticFile("/logo_metarefcard.png", "resources/www/static/logo_metarefcard.png")
	router.StaticFile("/banner_wc3.jpg", "resources/www/static/banner_wc3.jpg")
	router.StaticFile("/main.css", "resources/www/static/main.css")
	router.StaticFile("/script.js", "resources/www/static/script.js")

	// Index page
	router.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusFound, "/fs2020")
	})

	for _, game := range GamesInfo {
		label, _, handleRequest, matchGameInputToModel := game()
		router.GET(fmt.Sprintf("/%s", label), func(c *gin.Context) {
			c.HTML(http.StatusOK, fmt.Sprintf("%s.html", label), gin.H{
				"Title":   config.AppName,
				"Version": config.Version,
				"Domain":  config.Domain,
			})
		})
		// Flight simulator endpoint
		router.POST(fmt.Sprintf("/api/%s", label), func(c *gin.Context) {
			// Use the posted form data
			reqLog := common.NewLog()
			sendResponseWithLog(loadFormFiles(c, reqLog), handleRequest, matchGameInputToModel, reqLog, c)
		})
		if debugMode {
			router.GET(fmt.Sprintf("/test/%s", label), func(c *gin.Context) {
				// Use local files (specified on the command line)
				reqLog := common.NewLog()
				var localFiles [][]byte
				if files := gameArgs[label]; files != nil {
					localFiles = loadLocalFiles(*files, reqLog)
				}
				sendResponseWithLog(localFiles, handleRequest,
					matchGameInputToModel, reqLog, c)
			})
		}

	}

	// Pre-built preset game: Wing Commander III
	router.GET("/wc3", func(c *gin.Context) {
		presetLog := common.NewLog()
		c.HTML(http.StatusOK, "wc3.html", gin.H{
			"Title":   config.AppName,
			"Version": config.Version,
			"Domain":  config.Domain,
			"Presets": wc3.GetPresets(presetLog),
		})
	})
	router.GET("/api/wc3", func(c *gin.Context) {
		controllerID := c.Query("controller")
		sendPresetResponse(controllerID, c)
	})

	// Run on port 8080 unless PORT varilable specified
	port := os.Getenv("PORT")
	if len(port) == 0 {
		port = "8080"
	}
	return router, fmt.Sprintf(":%s", port)
}

func loadLocalFiles(files []string, log *common.Logger) [][]byte {
	var inputFiles [][]byte
	for _, filename := range files {
		file, err := os.ReadFile(filename)
		if err != nil {
			log.Err("Error reading file. %s", err)
		}
		inputFiles = append(inputFiles, file)
	}
	return inputFiles
}

func loadFormFiles(c *gin.Context, log *common.Logger) [][]byte {
	form, err := c.MultipartForm()
	if err != nil {
		log.Err("Error getting MultipartForm - %s", err)
		return make([][]byte, 0)
	}

	inputFiles := form.File["file"]
	return processMultipartFiles(inputFiles, log, func(fh *multipart.FileHeader) (multipart.File, error) {
		return fh.Open()
	})
}

// processMultipartFiles processes the files using a provided opener function
func processMultipartFiles(inputFiles []*multipart.FileHeader, log *common.Logger, 
	opener func(*multipart.FileHeader) (multipart.File, error)) [][]byte {
	
	files := make([][]byte, len(inputFiles))
	for idx, file := range inputFiles {
		contents, err := readMultipartFile(file, opener)
		if err != nil {
			log.Err("Error reading multipart file %s - %s", file.Filename, err)
			continue
		}
		files[idx] = contents
	}
	return files
}

func readMultipartFile(file *multipart.FileHeader, opener func(*multipart.FileHeader) (multipart.File, error)) ([]byte, error) {
	mp, err := opener(file)
	if err != nil {
		return nil, err
	}
	defer mp.Close()
	return io.ReadAll(mp)
}

func sendResponse(loadedFiles [][]byte, handler common.FuncRequestHandler,
	matchFunc common.FuncMatchGameInputToModel, c *gin.Context) {
	sendResponseWithLog(loadedFiles, handler, matchFunc, common.NewLog(), c)
}

func sendResponseWithLog(loadedFiles [][]byte, handler common.FuncRequestHandler,
	matchFunc common.FuncMatchGameInputToModel, log *common.Logger, c *gin.Context) {

	// Call game handler to generate image overlays
	gameData, gameBinds, gameDevices, gameContexts, gameLogo :=
		handler(loadedFiles, config, log)
	overlaysByImage := common.PopulateImageOverlays(gameDevices, config, log,
		gameBinds, gameData, matchFunc)

	// Now generate images from the overlays
	generatedFiles, _ := common.GenerateImages(overlaysByImage, gameContexts,
		gameLogo, config, log)

	writeCardHTMLResponse(generatedFiles, log, c)
}

func sendPresetResponse(controllerID string, c *gin.Context) {
	log := common.NewLog()

	overlaysByProfile, gameContexts, gameLogo, err := wc3.BuildOverlays(controllerID, config, log)
	if err != nil {
		c.Data(http.StatusBadRequest, "text/html; charset=utf-8",
			[]byte(fmt.Sprintf(`<p class="text-danger">%s</p>`, html.EscapeString(err.Error()))))
		return
	}

	generatedFiles, _ := common.GenerateImages(overlaysByProfile, gameContexts,
		gameLogo, config, log)

	writeCardHTMLResponse(generatedFiles, log, c)
}

func writeCardHTMLResponse(generatedFiles []bytes.Buffer, log *common.Logger, c *gin.Context) {
	// Generate HTML for images
	cardTempl := "resources/www/templates/refcard.html"
	t, err := template.New(path.Base(cardTempl)).ParseFiles(cardTempl)
	if err != nil {
		s := fmt.Sprintf("Error parsing card template - %s", err)
		log.Err("%s", s)
		if c != nil {
			c.Data(http.StatusInternalServerError, "text/html; charset=utf-8",
				[]byte(s))
		}
		return
	}

	// Render images using the extracted function
	renderImages(generatedFiles, t, c, log)

	// Generate HTML for logs
	logTempl := "resources/www/templates/log.html"
	l, err := template.New(path.Base(logTempl)).ParseFiles(logTempl)
	if err != nil {
		s := fmt.Sprintf("Error parsing logging template - %s", err)
		log.Err("%s", s)
		c.Data(http.StatusInternalServerError, "text/html; charset=utf-8", []byte(s))
	} else {
		var tpl bytes.Buffer
		err = l.Execute(&tpl, struct{ Logs []*common.LogEntry }{Logs: log.Entries})
		if err != nil {
			log.Err("Error executing logging template - %s", err)
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", tpl.Bytes())
	}
}

// renderImages renders generated images using the template and sends them as HTTP responses.
// Extracted from sendResponse for testability.
func renderImages(generatedFiles []bytes.Buffer, t *template.Template, c *gin.Context, log *common.Logger) {
	type base64Image struct {
		Base64Contents string
	}
	for _, file := range generatedFiles {
		image := base64Image{
			Base64Contents: base64.StdEncoding.EncodeToString(file.Bytes()),
		}
		var tpl bytes.Buffer
		if err := t.Execute(&tpl, image); err != nil {
			log.Err("Error executing image template - %s", err)
			continue
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", tpl.Bytes())
	}
}


// GameToInputFiles are the per-game arguments specified on the command line
type GameToInputFiles map[string]*Filenames

// Filenames are used for storing a list of CLI values
type Filenames []string

func (i *Filenames) String() string {
	return ""
}

// Set adds to the ArrayFlag
func (i *Filenames) Set(value string) error {
	*i = append(*i, value)
	return nil
}

// GetFilesFromDir returns a list of file names from a directory
func GetFilesFromDir(path string) (*Filenames, error) {
	files, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	testFiles := make(Filenames, 0, len(files))
	for _, f := range files {
		if !f.IsDir() {
			testFiles = append(testFiles, fmt.Sprintf("%s/%s", path, f.Name()))
		}
	}
	return &testFiles, nil
}
