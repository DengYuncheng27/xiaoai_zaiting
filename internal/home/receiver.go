package home

import (
	"archive/zip"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

type binaryFile struct{ name, path string }

// The host may stage native executables separately from the web image.
// Only allow these fixed file names. Never package receiver settings or
// private directories left by a previous installation.
func (a *App) receiverKit(kind string) []binaryFile {
	var osdir, suffix string
	switch kind {
	case "windows":
		osdir, suffix = "windows-amd64", ".exe"
	case "mac":
		osdir = "darwin-arm64"
	default:
		return nil
	}
	var files []binaryFile
	for _, base := range []string{"zaiting-output", "output"} {
		name := base + suffix
		path := filepath.Join(a.cfg.Dir, "receivers", osdir, name)
		st, err := os.Lstat(path)
		if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 32<<20 {
			return nil
		}
		files = append(files, binaryFile{name, path})
	}
	return files
}

func (a *App) receiverPackages() []string {
	var kinds []string
	for _, k := range []string{"windows", "mac"} {
		if len(a.receiverKit(k)) > 0 {
			kinds = append(kinds, k)
		}
	}
	return kinds
}

func downloadKit(w http.ResponseWriter, kind string, files []binaryFile, config object) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=\"zaiting-output-"+kind+".zip\"")
	z := zip.NewWriter(w)
	defer z.Close()
	write := func(name string, mode os.FileMode) (io.Writer, error) {
		h := zip.FileHeader{Name: name, Method: zip.Store}
		h.SetMode(mode)
		return z.CreateHeader(&h)
	}
	for _, f := range files {
		src, err := os.Open(f.path)
		if err != nil {
			return
		}
		dst, err := write(f.name, 0700)
		if err == nil {
			_, err = io.Copy(dst, src)
		}
		src.Close()
		if err != nil {
			return
		}
	}
	usage := "请把压缩包解压到自己的私有文件夹。receiver.json 是这台电脑的配对凭据，请勿转发或复制到其他电脑。\n"
	if kind == "mac" {
		usage += "适用于 Apple 芯片的 Mac。请先安装 FFmpeg，再在这个目录的终端运行 ./zaiting-output 。如有提示，请允许访问本地网络。\n"
	} else {
		usage += "适用于 64 位 Windows。请先将 ffmpeg.exe 放到此目录或系统 PATH，再双击 zaiting-output.exe 。程序在后台运行。\n"
	}
	usage += "保持接收程序运行，回到「在听」的「设备管理」，展开「新发现」添加音箱。电脑的系统音量不会改变。"
	dst, err := write("使用说明.txt", 0600)
	if err != nil {
		return
	}
	if _, err = io.WriteString(dst, usage); err != nil {
		return
	}
	dst, err = write("receiver.json", 0600)
	if err == nil {
		_ = json.NewEncoder(dst).Encode(config)
	}
}
