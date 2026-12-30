package factory

// 文件职责：按 PNG 格式流式压缩、封装蓝图报告的行带数据。
// 使用：ReportStitchStore 在拼接时顺序写入行带并完成尾块。
// 边界：只写调用方提供的文件，临时文件与目标替换由会话管理。

import (
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
)

const idatChunkBufferSize = 64 * 1024

// idatChunkWriter 职责：将 zlib 压缩流按固定块大小打包为合法 PNG IDAT 数据块；使用：streamPNGWriter；边界：不负责关闭底层文件。
type idatChunkWriter struct {
	file    *os.File
	buf     []byte
	written int64
}

func newIDATChunkWriter(f *os.File) *idatChunkWriter {
	return &idatChunkWriter{file: f, buf: make([]byte, 0, idatChunkBufferSize)}
}

func (w *idatChunkWriter) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		space := cap(w.buf) - len(w.buf)
		if space == 0 {
			if err := w.Flush(); err != nil {
				return 0, err
			}
			space = cap(w.buf)
		}
		n := len(p)
		if n > space {
			n = space
		}
		w.buf = append(w.buf, p[:n]...)
		p = p[n:]
	}
	return total, nil
}

func (w *idatChunkWriter) Flush() error {
	if len(w.buf) == 0 {
		return nil
	}
	n, err := writePNGChunk(w.file, "IDAT", w.buf)
	w.written += n
	w.buf = w.buf[:0]
	return err
}

func writePNGChunk(f *os.File, chunkType string, data []byte) (int64, error) {
	var head [8]byte
	binary.BigEndian.PutUint32(head[0:4], uint32(len(data)))
	copy(head[4:8], chunkType)
	if _, err := f.Write(head[:]); err != nil {
		return 0, err
	}
	if len(data) > 0 {
		if _, err := f.Write(data); err != nil {
			return 0, err
		}
	}
	h := crc32.NewIEEE()
	_, _ = h.Write(head[4:8])
	if len(data) > 0 {
		_, _ = h.Write(data)
	}
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], h.Sum32())
	if _, err := f.Write(crcBuf[:]); err != nil {
		return 0, err
	}
	return int64(12 + len(data)), nil
}

// streamPNGWriter 职责：按扫描行自上而下无损流式编码 24-bit RGB PNG（Sub 滤波 + BestSpeed zlib）；使用：reportStitchSession；边界：总写入行数必须严格等于 height。
type streamPNGWriter struct {
	file        *os.File
	width       int
	height      int
	rowsWritten int
	idat        *idatChunkWriter
	zw          *zlib.Writer
	filterRow   []byte
	written     int64
}

func newStreamPNGWriter(f *os.File, width, height int) (*streamPNGWriter, error) {
	if _, err := f.Write(pngSignature); err != nil {
		return nil, err
	}
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(width))
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(height))
	ihdr[8] = 8 // 8-bit 通道深度
	ihdr[9] = 2 // 24-bit Truecolour RGB（工程图纸底色全不透明，无损且省 25% 体积与内存）
	ihdr[10] = 0
	ihdr[11] = 0
	ihdr[12] = 0
	n, err := writePNGChunk(f, "IHDR", ihdr[:])
	if err != nil {
		return nil, err
	}
	idat := newIDATChunkWriter(f)
	zw, err := zlib.NewWriterLevel(idat, zlib.BestSpeed)
	if err != nil {
		return nil, err
	}
	return &streamPNGWriter{
		file:      f,
		width:     width,
		height:    height,
		idat:      idat,
		zw:        zw,
		filterRow: make([]byte, 1+width*3),
		written:   int64(len(pngSignature)) + n,
	}, nil
}

// WriteRGBRows 职责：将一段连续 RGB 像素行（每行 width*3 字节）以 PNG Sub 滤波写入流式压缩器；使用：行带提交时；边界：不可超过声明的总高度。
func (w *streamPNGWriter) WriteRGBRows(rgb []byte, rowCount int) error {
	stride := w.width * 3
	if rowCount < 0 || w.rowsWritten+rowCount > w.height {
		return fmt.Errorf("工程报告拼接行数越界（已写 %d + %d，总高 %d）", w.rowsWritten, rowCount, w.height)
	}
	if len(rgb) < rowCount*stride {
		return fmt.Errorf("工程报告行带缓冲长度不足")
	}
	dst := w.filterRow
	dst[0] = 1 // PNG Filter Type 1 (Sub, bpp=3)
	for r := 0; r < rowCount; r++ {
		src := rgb[r*stride : (r+1)*stride]
		if stride >= 3 {
			dst[1] = src[0]
			dst[2] = src[1]
			dst[3] = src[2]
			for i := 3; i < stride; i++ {
				dst[1+i] = src[i] - src[i-3]
			}
		}
		if _, err := w.zw.Write(dst); err != nil {
			return err
		}
	}
	w.rowsWritten += rowCount
	return nil
}

func (w *streamPNGWriter) Close() (int64, error) {
	if w.rowsWritten != w.height {
		return 0, fmt.Errorf("工程报告拼接未完整（已写入 %d / %d 行）", w.rowsWritten, w.height)
	}
	if err := w.zw.Close(); err != nil {
		return 0, err
	}
	if err := w.idat.Flush(); err != nil {
		return 0, err
	}
	n, err := writePNGChunk(w.file, "IEND", nil)
	if err != nil {
		return 0, err
	}
	return w.written + w.idat.written + n, nil
}
