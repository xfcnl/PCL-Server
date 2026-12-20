module pcldaemon

go 1.23.0

require github.com/jchv/go-webview2 v0.0.0

require (
	github.com/jchv/go-winloader v0.0.0-20250406163304-c1995be93bd1 // indirect
	golang.org/x/sys v0.0.0-20210218145245-beda7e5e158e // indirect
)

// 依赖全部收进仓库内 third_party/，clone 即可编译，不依赖外部网络与 go.sum。
// 如需升级：替换 third_party/ 下对应目录，并同步更新 replace 路径。
replace github.com/jchv/go-webview2 => ./third_party/go-webview2

replace github.com/jchv/go-winloader => ./third_party/go-winloader

replace golang.org/x/sys => ./third_party/x-sys
