# 部署 Rally 服务器

[English](README.md) | [简体中文](README.zh-CN.md)

> **安全警告**：`rally serve` **只使用明文 HTTP**，**切勿直接暴露到公网**。请运行在 localhost、私有内网 / VPN（如 Tailscale 或 WireGuard），或置于终止 HTTPS 且限制来源的反向代理之后。

## 单二进制运行

Rally 数据全部保存在一个 SQLite 文件中，**只能单副本运行**（不要让多个进程同时打开同一份库文件）。

```sh
openssl rand -hex 24 | tr -d '\n' > ~/rally-key.txt
chmod 600 ~/rally-key.txt
RALLY_KEY="$(cat ~/rally-key.txt)" rally serve \
  --listen 127.0.0.1:8080 \
  --data ./rally.db
```

在多用户机器上请通过环境变量 `RALLY_KEY` 传入开轮口令，避免 `--key` 出现在进程列表中。

## Docker 运行

在仓库根目录构建非 root（`65532:65532`）极简 `scratch` 镜像：

```sh
VERSION=$(tr -d ' \n' < VERSION)
docker build -f deploy/Dockerfile --build-arg VERSION="${VERSION}" -t rally:"${VERSION}" .
```

挂载持久化卷到 `/data` 启动：

```sh
docker run -d --name rally \
  --restart unless-stopped \
  -p 127.0.0.1:8080:8080 \
  -e RALLY_KEY="$(cat ~/rally-key.txt)" \
  -v rally-data:/data \
  rally:"${VERSION}" \
  serve --listen 0.0.0.0:8080 --data /data/rally.db --wait-limit 9m
```

## 反向代理与长连接保活（`rally wait`）

单次 `/v1/wait` 请求最长挂起 `--wait-limit`（默认 `9m`）。等待期间服务端每 `--keepalive`（默认 `1m`）写一个空格保活，避免中间代理把连接当成空闲断开。

- 服务端已返回 `X-Accel-Buffering: no`，nginx 会关闭应答缓冲边收边转；
- 其他反向代理请手动关闭响应缓冲，并把读超时调到高于 `--wait-limit + 30s`（如 `10m`～`15m`）。

## 备份与迁移

正常停掉服务器后拷贝 `rally.db`，在新位置用 `--data` 指向该文件启动即可。如果服务器地址变了，在各机器的 `~/.config/rally/servers` 中添加新地址并替换链接/凭据中的域名部分。
