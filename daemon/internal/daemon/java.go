package daemon

import (
	"context"
	"fmt"
	"time"

	"pcldaemon/internal/javaenv"
)

// pickJavaFor 为某 MC 版本挑选本机 Java（包级变量，便于测试替换）。
var pickJavaFor = func(ctx context.Context, mcVersion string) *javaenv.Installation {
	return javaenv.PickFor(mcVersion, javaenv.Detect(ctx, false))
}

// JavaStatus Java 环境检测结果（HTTP /api/java 与 MCP 共用）。
type JavaStatus struct {
	Installs      []javaenv.Installation `json:"installs"`
	Required      int                    `json:"required"`                // 实例需要的 Java 主版本；0 表示不限制
	RequiredLabel string                 `json:"requiredLabel,omitempty"` // 如 "Java 21"
	Selected      string                 `json:"selected,omitempty"`      // 按实例 MC 版本自动匹配到的 java 路径
	Root          string                 `json:"root"`                    // 托管下载目录
	DownloadBusy  bool                   `json:"downloadBusy"`
	DownloadText  string                 `json:"downloadText,omitempty"`
}

// JavaStatus 查询 Java 环境；mcVersion 非空时额外计算该 MC 版本的需求与自动匹配结果。
// refresh=true 强制重新扫描（不复用检测缓存）。
func (h *Hub) JavaStatus(ctx context.Context, mcVersion string, refresh bool) JavaStatus {
	installs := javaenv.Detect(ctx, refresh)
	if installs == nil {
		installs = []javaenv.Installation{}
	}
	st := JavaStatus{Installs: installs, Root: javaenv.DefaultRoot()}
	if mcVersion != "" {
		st.Required = javaenv.RequiredMajor(mcVersion)
		st.RequiredLabel = javaenv.MajorLabel(st.Required)
		if pick := javaenv.PickFor(mcVersion, installs); pick != nil {
			st.Selected = pick.Path
		}
	}
	h.dlMu.Lock()
	st.DownloadBusy, st.DownloadText = h.javaBusy, h.javaText
	h.dlMu.Unlock()
	return st
}

// InstallJava 在后台下载并安装指定主版本的 Adoptium Temurin JRE 到托管目录。
// 进度文本通过 JavaStatus 暴露，关键节点写入日志广播。已有任务进行中时返回错误。
func (h *Hub) InstallJava(major int) error {
	h.dlMu.Lock()
	if h.javaBusy {
		h.dlMu.Unlock()
		return fmt.Errorf("已有 Java 下载任务进行中（%s）", h.javaText)
	}
	h.javaBusy = true
	h.javaText = fmt.Sprintf("正在查询 Java %d 的下载地址…", major)
	h.dlMu.Unlock()

	setText := func(t string) {
		h.dlMu.Lock()
		h.javaText = t
		h.dlMu.Unlock()
	}

	go func() {
		defer func() {
			h.dlMu.Lock()
			h.javaBusy, h.javaText = false, ""
			h.dlMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()

		h.LogAll(fmt.Sprintf("[Java] 开始下载 Adoptium Temurin JRE %d（源：api.adoptium.net）…", major))
		inst, err := javaenv.Install(ctx, major, func(phase string, pct int) {
			switch phase {
			case "query":
				setText(fmt.Sprintf("正在查询 Java %d 的下载地址…", major))
			case "download":
				setText(fmt.Sprintf("正在下载 Java %d … %d%%", major, pct))
			case "verify":
				setText("正在校验安装包…")
			case "extract":
				setText("正在解压 Java…")
			case "done":
				setText(fmt.Sprintf("Java %d 安装完成", major))
			}
		})
		if err != nil {
			h.LogAll(fmt.Sprintf("[Java 安装失败] %v", err))
			return
		}
		h.LogAll(fmt.Sprintf("[Java 已安装] %s（%s）→ %s", inst.Version, inst.Vendor, inst.Path))
	}()
	return nil
}
