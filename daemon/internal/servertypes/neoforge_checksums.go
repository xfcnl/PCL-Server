package servertypes

// 代码生成，请勿手改：NeoForge 安装器（neoforge-<ver>-installer.jar）的 SHA-256 预置表。
//
// 背景：NeoForge 官方 maven（maven.neoforged.net）在部分网络（如国内）不可达，
// 其国内镜像（BMCLAPI）也不代理 .sha1 / .sha256 校验文件，导致无法在线获取校验值。
// 这里预置每条 Minecraft 版本线「最新稳定版」安装器的 SHA-256（值为 sha256sum，
// 取自 BMCLAPI 镜像的官方安装器文件，2026-12-24 生成），Resolve 时可直接命中、离线可用。
// 其它未收录的版本仍会尝试在线拉取校验文件（BMCLAPI maven 代理 → 官方 maven）。
// 重新生成：遍历 https://bmclapi2.bangbang93.com/neoforge/list/<mc> 取稳定版最新，
// 下载 https://bmclapi2.bangbang93.com/neoforge/version/<ver>/download/installer 后计算 sha256。
var neoforgePinnedSHA256 = map[string]string{
	"26.3.0.119": "59c2e0cc29382afba2935f8314e42d5f4ce8b22b361a7ed27a15cedcd21a7309",
	"26.2.0.95":  "2805c5c90a31223815979aa9feaaf7fb3a1859d5c09cdd8d6c8a14442ab6f2a8",
	"26.1.2.130": "69f726f2cb88755cb2a3d1dfb1cd36639594e511af00e5e242ed79122a29723f",
	"21.11.48":   "1f14a4bac4aa885a497550fa5a8374451b7014cec27e1bb69ab16742fb689db0",
	"21.10.64":   "6adb1f063358b22b050834323a4f68df47c93d082bc49a8a0a97aec22b789427",
	"21.8.57":    "12eea65d823b1e1e2d3133d5b48acef7881f7d66ad1c585772ae1fe1851d4311",
	"21.5.101":   "a337d3d6de4b0bc5e0c38bde829078b071ddd55352395b944f4f9020a1b37974",
	"21.4.161":   "3696ad5d47dee24b09a557c98289a82834ef539fee7634ebd26e1e6ea92b881b",
	"21.3.100":   "8e6cde696f86e20d6d5b95d95d67baf7fbfc6370f1afc82c2323137f5a255dc8",
	"21.1.268":   "6e9da1f350ab34b303ebdec2d446389bd176632d84b61f7ba52eb5a80086c8ff",
	"21.0.167":   "41f27bce9874fdb51040eb76ca89830c49e0dd0be4261a9dabbab3cd7c9f1687",
	"20.6.144":   "c3d5ba609ba9fbc6e49cd1aa0968234728c89cc726b49fe29d71e2b481a1b3d0",
	"20.4.253":   "8f1413379067059acc0151444b17536cfad97756d99fc70e45587bf229c986fa",
	"20.2.93":    "f2badd12f9e5d0cef4d2c9143d1ae2e008345fa7438e89cee629c13e33de00c7",
}
