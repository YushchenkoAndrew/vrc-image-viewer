package src

import (
	"errors"
	"grape/src/common/config"
	"grape/src/common/dto/request"
	"grape/src/common/dto/response"
	"net/http"

	"github.com/gin-gonic/gin"
)

type IndexT interface {
	Copy(c *gin.Context)
	GetImages(c *gin.Context)
	UploadImage(c *gin.Context)
	DeleteImage(c *gin.Context)
	GetImageSettings(c *gin.Context)
	PostImageSettings(c *gin.Context)
}

type indexController struct {
	service *IndexService
}

func NewIndexController(s *IndexService) IndexT {
	return &indexController{service: s}
}

// @Summary Copy
// @Accept json
// @Produce application/json
// @Produce application/xml
// @Success 200 {object} interface{}
// @Router /copy [post]
func (c *indexController) Copy(ctx *gin.Context) {
	var body map[string]string
	ctx.ShouldBindJSON(&body)

	err := c.service.Copy(body["query"])
	response.Handler(ctx, http.StatusNoContent, gin.H{}, err)
}

// @Summary GetImages
// @Accept json
// @Produce application/json
// @Produce application/xml
// @Success 200 {object} interface{}
// @Router /images [get]
func (c *indexController) GetImages(ctx *gin.Context) {
	dto := request.NewPageDto()

	if err := ctx.ShouldBindQuery(&dto); err != nil {
		response.BadRequest(ctx, err)
		return
	}

	res := c.service.FindAll(dto)
	response.Handler(ctx, http.StatusOK, res, nil)
}

// @Summary DeleteImage
// @Accept json
// @Produce application/json
// @Produce application/xml
// @Param id path string true "Image mda5 id"
// @Success 200 {object} interface{}
// @Router /images/:id [delete]
func (c *indexController) DeleteImage(ctx *gin.Context) {
	res := c.service.DeleteImage(ctx.Param("id"))
	response.Handler(ctx, http.StatusOK, res, nil)
}

// @Summary PostImageSettings
// @Accept json
// @Produce application/json
// @Produce application/xml
// @Success 200 {object} interface{}
// @Router /images/:id/settings [post]
func (c *indexController) PostImageSettings(ctx *gin.Context) {
	var body request.SettingsCreateDto
	if err := ctx.ShouldBind(&body); err != nil {
		response.BadRequest(ctx, err)
		return
	}

	c.service.PostImageSettings(ctx.Param("id"), &body)
	response.Handler(ctx, http.StatusNoContent, gin.H{}, nil)
}

// @Summary GetImageSettings
// @Accept json
// @Produce application/json
// @Produce application/xml
// @Success 200 {object} interface{}
// @Router /images/:id/settings [get]
func (c *indexController) GetImageSettings(ctx *gin.Context) {
	res, err := c.service.GetImageSettings(ctx.Param("id"))
	response.Handler(ctx, http.StatusOK, res, err)
}

// @Summary UploadImage
// @Accept multipart/form-data
// @Produce application/json
// @Param file formData file true "Image (PNG, JPEG, WebP or GIF)"
// @Param name formData string false "File name without extension"
// @Success 201 {object} interface{}
// @Router /images [post]
func (c *indexController) UploadImage(ctx *gin.Context) {
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, config.MAX_UPLOAD_SIZE+(1<<20))

	fh, err := ctx.FormFile("file")
	if err != nil {
		response.BadRequest(ctx, err)
		return
	}

	res, err := c.service.UploadImage(fh, ctx.PostForm("name"))
	if errors.Is(err, errors.New("invalid upload")) {
		response.BadRequest(ctx, err)
		return
	}

	response.Handler(ctx, http.StatusCreated, res, err)
}
