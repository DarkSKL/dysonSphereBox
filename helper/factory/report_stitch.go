package factory

// 文件职责：实现蓝图工程报告原画材质的无损分块流式 PNG 拼接写入，规避浏览器单画布尺寸与整图内存上限。
// 使用：由 factory 服务在原生保存对话框确认路径后依次调用 Begin -> Append(逐行带从左到右) -> Finish（失败或取消调用 Abort）。
// 边界：仅接受已校验路径的 .png 普通文件，峰值行带缓存严格受控于 32 MiB 以内，写入失败或中止自动清理临时文件，不截断既有目标文件。

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// 拼接画布安全尺寸与内存上限：允许单边最高 65536 像素、总像素最高 10 亿，覆盖超大型原画蓝图且防止畸形参数。
	minReportStitchEdge   = 240
	maxReportStitchEdge   = 65536
	maxReportStitchPixels = int64(1024) * 1024 * 1024
	// 单块横向步长与单行带内存预算：行带 RGB 缓冲（width * bandH * 3）上限约 24 MiB。
	defaultReportTileWidth = 2048
	minReportBandHeight    = 128
	maxReportBandHeight    = 1024
	maxBandRGBBytes        = 24 * 1024 * 1024
	// 活跃会话数与空闲超时上限，防止前端异常中断后残留未清理临时文件。
	maxActiveStitchSessions = 4
	stitchSessionTTL        = 15 * time.Minute
)

// reportStitchSession 职责：维护单次拼接的行带和文件状态。使用：按会话标识查找。边界：标识由存储表索引持有。
type reportStitchSession struct {
	target     string
	tempPath   string
	file       *os.File
	writer     *streamPNGWriter
	width      int
	height     int
	bandHeight int
	curBandY   int
	curBandH   int
	bandBuf    []byte
	updatedAt  time.Time
}

func (s *reportStitchSession) cleanup() {
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	if s.tempPath != "" {
		_ = os.Remove(s.tempPath)
		s.tempPath = ""
	}
	s.bandBuf = nil
}

func (s *reportStitchSession) flushCurrentBand() error {
	if s.curBandH <= 0 {
		return nil
	}
	if err := s.writer.WriteRGBRows(s.bandBuf, s.curBandH); err != nil {
		return err
	}
	s.curBandY += s.curBandH
	s.curBandH = 0
	return nil
}

func (s *reportStitchSession) initBand(bandY int) {
	rem := s.height - bandY
	h := s.bandHeight
	if rem < h {
		h = rem
	}
	need := s.width * h * 3
	if len(s.bandBuf) < need {
		s.bandBuf = make([]byte, need)
	} else {
		clear(s.bandBuf[:need])
	}
	s.curBandY = bandY
	s.curBandH = h
}

// ReportStitchStore 职责：管理并发有界的工程报告分块拼接会话；使用：factory.Service 零值嵌入；边界：线程安全，过期或失败自动删除临时文件。
type ReportStitchStore struct {
	mu       sync.Mutex
	sessions map[string]*reportStitchSession
}

func (st *ReportStitchStore) pruneLocked(now time.Time) {
	for id, s := range st.sessions {
		if now.Sub(s.updatedAt) > stitchSessionTTL {
			s.cleanup()
			delete(st.sessions, id)
		}
	}
}

func computeReportBandHeight(width, height int) int {
	bandH := maxBandRGBBytes / (width * 3)
	if bandH > maxReportBandHeight {
		bandH = maxReportBandHeight
	}
	if bandH < minReportBandHeight {
		bandH = minReportBandHeight
	}
	if bandH > height {
		bandH = height
	}
	return bandH
}

func newStitchSessionID() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

// Begin 职责：校验目标路径与画布尺寸并初始化流式 PNG 临时文件会话；使用：BeginReportStitch；边界：拒绝非 .png 扩展或非常规目标文件。
func (st *ReportStitchStore) Begin(target string, width, height int) (sessionID string, tileWidth, bandHeight int, err error) {
	if width < minReportStitchEdge || width > maxReportStitchEdge || height < minReportStitchEdge || height > maxReportStitchEdge {
		return "", 0, 0, fmt.Errorf("工程报告拼接单边尺寸须在 %d 到 %d 像素之间", minReportStitchEdge, maxReportStitchEdge)
	}
	if int64(width)*int64(height) > maxReportStitchPixels {
		return "", 0, 0, fmt.Errorf("工程报告总像素超过 10 亿上限，请拆分分区导出")
	}
	if !strings.EqualFold(filepath.Ext(target), ".png") {
		return "", 0, 0, fmt.Errorf("请选择 .png 文件")
	}
	if info, statErr := os.Lstat(target); statErr == nil {
		if !info.Mode().IsRegular() {
			return "", 0, 0, fmt.Errorf("导出目标必须是普通文件")
		}
	} else if !os.IsNotExist(statErr) {
		return "", 0, 0, statErr
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	now := time.Now()
	st.pruneLocked(now)
	if len(st.sessions) >= maxActiveStitchSessions {
		return "", 0, 0, fmt.Errorf("同时进行的工程报告拼接任务过多，请等待现有导出完成")
	}

	f, err := os.CreateTemp(filepath.Dir(target), ".dsbox-report-stitch-*.tmp")
	if err != nil {
		return "", 0, 0, err
	}
	tempPath := f.Name()
	writer, err := newStreamPNGWriter(f, width, height)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(tempPath)
		return "", 0, 0, err
	}
	id, err := newStitchSessionID()
	if err != nil {
		_ = f.Close()
		_ = os.Remove(tempPath)
		return "", 0, 0, err
	}

	bandH := computeReportBandHeight(width, height)
	tileW := defaultReportTileWidth
	if tileW > width {
		tileW = width
	}
	sess := &reportStitchSession{
		target:     target,
		tempPath:   tempPath,
		file:       f,
		writer:     writer,
		width:      width,
		height:     height,
		bandHeight: bandH,
		updatedAt:  now,
	}
	sess.initBand(0)
	if st.sessions == nil {
		st.sessions = make(map[string]*reportStitchSession)
	}
	st.sessions[id] = sess
	return id, tileW, bandH, nil
}

// AppendTile 职责：解码单片分块 PNG 并写入当前行带缓冲，换带时自动将已完成行带流式落盘；使用：AppendReportTile；边界：要求前端严格按行带自上而下送图，防止乱序造成缺失行。
func (st *ReportStitchStore) AppendTile(sessionID string, tileX, tileY int, pngBase64 string) error {
	raw, err := DecodePNGPayload(pngBase64)
	if err != nil {
		return err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("解码工程报告分块失败：%w", err)
	}
	bounds := img.Bounds()
	tw := bounds.Dx()
	th := bounds.Dy()
	if tw <= 0 || th <= 0 {
		return fmt.Errorf("工程报告分块尺寸无效")
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.sessions[sessionID]
	if !ok {
		return fmt.Errorf("工程报告拼接会话不存在或已结束")
	}
	sess.updatedAt = time.Now()

	if tileX < 0 || tileY < 0 || tileX+tw > sess.width || tileY+th > sess.height {
		return fmt.Errorf("分块坐标 (%d,%d,%dx%d) 超出总画布 (%dx%d)", tileX, tileY, tw, th, sess.width, sess.height)
	}
	if tileY == sess.curBandY+sess.curBandH {
		if err := sess.flushCurrentBand(); err != nil {
			return err
		}
		sess.initBand(tileY)
	}
	if tileY != sess.curBandY || th != sess.curBandH {
		return fmt.Errorf("分块行带不连续：期望 y=%d h=%d，收到 y=%d h=%d", sess.curBandY, sess.curBandH, tileY, th)
	}

	blitImageRGB(sess.bandBuf, sess.width, tileX, img)
	return nil
}

// blitImageRGB 职责：将已解码分块无损拷贝至行带 RGB 缓冲；使用：AppendTile；边界：快速路径覆盖 NRGBA/RGBA，其余图像格式退回标准颜色接口。
func blitImageRGB(dst []byte, dstWidth, dstX int, img image.Image) {
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	dstStride := dstWidth * 3

	switch src := img.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			so := src.PixOffset(b.Min.X, b.Min.Y+y)
			do := y*dstStride + dstX*3
			for x := 0; x < w; x++ {
				dst[do] = src.Pix[so]
				dst[do+1] = src.Pix[so+1]
				dst[do+2] = src.Pix[so+2]
				so += 4
				do += 3
			}
		}
	case *image.RGBA:
		for y := 0; y < h; y++ {
			so := src.PixOffset(b.Min.X, b.Min.Y+y)
			do := y*dstStride + dstX*3
			for x := 0; x < w; x++ {
				a := src.Pix[so+3]
				if a == 255 || a == 0 {
					dst[do] = src.Pix[so]
					dst[do+1] = src.Pix[so+1]
					dst[do+2] = src.Pix[so+2]
				} else {
					af := uint32(a)
					dst[do] = uint8(min(255, (uint32(src.Pix[so])*255+af/2)/af))
					dst[do+1] = uint8(min(255, (uint32(src.Pix[so+1])*255+af/2)/af))
					dst[do+2] = uint8(min(255, (uint32(src.Pix[so+2])*255+af/2)/af))
				}
				so += 4
				do += 3
			}
		}
	default:
		for y := 0; y < h; y++ {
			do := y*dstStride + dstX*3
			for x := 0; x < w; x++ {
				r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				dst[do] = uint8(r >> 8)
				dst[do+1] = uint8(g >> 8)
				dst[do+2] = uint8(bl >> 8)
				do += 3
			}
		}
	}
}

// Finish 职责：提交末行带、写入 PNG 尾块并原子替换目标文件；使用：FinishReportStitch；边界：无论成功失败均移除会话并清理未落盘临时文件。
func (st *ReportStitchStore) Finish(sessionID string) (target string, writtenBytes int64, err error) {
	st.mu.Lock()
	sess, ok := st.sessions[sessionID]
	if ok {
		delete(st.sessions, sessionID)
	}
	st.mu.Unlock()
	if !ok {
		return "", 0, fmt.Errorf("工程报告拼接会话不存在或已结束")
	}

	defer func() {
		if err != nil {
			sess.cleanup()
		}
	}()

	if err = sess.flushCurrentBand(); err != nil {
		return "", 0, err
	}
	writtenBytes, err = sess.writer.Close()
	if err != nil {
		return "", 0, err
	}
	if err = sess.file.Sync(); err != nil {
		return "", 0, err
	}
	if err = sess.file.Close(); err != nil {
		sess.file = nil
		return "", 0, err
	}
	sess.file = nil
	if err = os.Rename(sess.tempPath, sess.target); err != nil {
		return "", 0, err
	}
	sess.tempPath = ""
	sess.bandBuf = nil
	return sess.target, writtenBytes, nil
}

// Abort 职责：中止并清理指定拼接会话及临时文件；使用：前端取消或异常回滚；边界：幂等，已关闭会话不报错。
func (st *ReportStitchStore) Abort(sessionID string) {
	if sessionID == "" {
		return
	}
	st.mu.Lock()
	sess, ok := st.sessions[sessionID]
	if ok {
		delete(st.sessions, sessionID)
	}
	st.mu.Unlock()
	if ok {
		sess.cleanup()
	}
}
