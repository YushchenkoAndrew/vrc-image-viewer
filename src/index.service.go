package src

import (
	"errors"
	"fmt"
	"grape/src/common/config"
	"grape/src/common/dto/request"
	"grape/src/common/dto/response"
	"grape/src/common/helper"
	"grape/src/common/service"
	"grape/src/types"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type IndexService struct {
	config *config.Config
	links  map[string]string
	cache  map[string]string
	mtx    sync.Mutex
}

func NewIndexService(s *service.CommonService) *IndexService {
	return (&IndexService{config: s.Config, links: make(map[string]string), cache: make(map[string]string)}).fill().sync()
}

func (c *IndexService) compress(file string) string {
	src := filepath.Join(c.config.Vrchat.Dst, filepath.Base(file))
	dst := filepath.Join(c.config.Vrchat.Dst, "thumbnails", filepath.Base(file))

	helper.Thumbnail(src, dst, 30)

	return file
}

func (c *IndexService) fill() *IndexService {
	entries, _ := os.ReadDir(c.config.Vrchat.Dst)
	for _, f := range entries {
		if f.IsDir() {
			continue
		}

		file := filepath.Join(filepath.Base(c.config.Vrchat.Dst), f.Name())
		c.links[helper.Btoa(file)] = c.compress(file)
	}

	return c
}

func (c *IndexService) sync() *IndexService {
	entries, _ := os.ReadDir(c.config.Vrchat.Src)

	for _, d := range entries {
		if d.IsDir() {
			entries, _ := os.ReadDir(filepath.Join(c.config.Vrchat.Src, d.Name()))

			for _, f := range entries {
				file := filepath.Join(filepath.Base(c.config.Vrchat.Dst), f.Name())

				if _, ok := c.links[helper.Btoa(file)]; !ok {
					exec.Command("mv", filepath.Join(c.config.Vrchat.Src, d.Name(), f.Name()), filepath.Join(c.config.Vrchat.Dst, f.Name())).Run()
					c.links[helper.Btoa(file)] = c.compress(file)
				}
			}
		}
	}

	return c
}

func (c *IndexService) Copy(query string) error {
	cmds := []*exec.Cmd{exec.Command("xsel", "-ib"), exec.Command("wl-copy")}

	for _, cmd := range cmds {
		cmd.Stdin = strings.NewReader(query)
		if err := cmd.Run(); err != nil {
			fmt.Printf("%v\n", err)
			return err
		}
	}

	return nil
}

func (c *IndexService) FindAll(dto *request.PageDto) interface{} {
	keys := slices.Collect(maps.Values(c.sync().links))
	slices.Sort(keys)
	slices.Reverse(keys)
	return gin.H{"files": dto.Paginate(keys)}
}

func (c *IndexService) DeleteImage(id string) interface{} {
	if file, ok := c.links[id]; ok {
		delete(c.links, id)

		os.Remove(filepath.Join(c.config.Vrchat.Dst, filepath.Base(file)))
		os.Remove(filepath.Join(c.config.Vrchat.Dst, "thumbnails", filepath.Base(file)))
	}

	return gin.H{}
}

func (c *IndexService) PostImageSettings(id string, body *request.SettingsCreateDto) interface{} {
	c.cache[id] = body.Settings
	return gin.H{}
}

func (c *IndexService) GetImageSettings(id string) (*response.SettingsResponseDto, error) {
	var res response.SettingsResponseDto

	if settings, ok := c.cache[id]; ok {
		res.Settings = settings
		return &res, nil
	}

	return nil, fmt.Errorf("Settings for %s doesn't exist", id)
}

func (c *IndexService) UploadImage(fh *multipart.FileHeader, name string) (gin.H, error) {

	if fh.Size <= 0 || fh.Size > config.MAX_UPLOAD_SIZE {
		return nil, fmt.Errorf("%w: file must be between 1 byte and %d MB", errors.New("invalid upload"), config.MAX_UPLOAD_SIZE>>20)
	}

	in, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer in.Close()

	// Decide the type from the bytes, not from what the client claims.
	head := make([]byte, 512)
	n, _ := io.ReadFull(in, head)
	ext, ok := types.ImageTypeMap[http.DetectContentType(head[:n])]
	if !ok {
		return nil, fmt.Errorf("%w: only PNG, JPEG, WebP and GIF images are accepted", errors.New("invalid upload"))
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	base := helper.SanitizeName(name)
	if base == "" {
		base = "VRChat_" + time.Now().Format("2006-01-02_15-04-05.000")
	}

	dir := c.config.Vrchat.Dst
	out, filename, err := helper.CreateUnique(dir, base, ext)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(out.Name())
		return nil, err
	}
	if err := out.Close(); err != nil {
		os.Remove(out.Name())
		return nil, err
	}

	// Same shape as fill(): "<dst dir name>/<file>", keyed by its base64 id.
	file := filepath.Join(filepath.Base(dir), filename)
	id := helper.Btoa(file)

	c.mtx.Lock()
	c.links[id] = c.compress(file) // also writes the thumbnail
	c.mtx.Unlock()

	return gin.H{"file": file, "id": id, "name": filename}, nil
}
