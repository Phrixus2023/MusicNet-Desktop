// Package identity 把 MusicNet 的节点身份改为复用本机统一 Yao-Core 宿主的身份：
// 不再读写本地 identity.json，不持有私钥；签名走宿主 /api/host/v1/identity/sign。
package identity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"musicnet/internal/hostcore"
	"musicnet/internal/hostcore/yaomeeting"
)

type Identity struct {
	client   *hostcore.Client
	nodeID   string
	edPub    []byte
	powNonce uint64
}

// FromClient 从宿主 /node/info 的见面卡中取出身份公钥材料。
func FromClient(c *hostcore.Client) (*Identity, error) {
	if c == nil {
		return nil, errors.New("identity: 缺少宿主客户端")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	info, err := c.NodeInfo(ctx)
	if err != nil {
		return nil, err
	}
	if info.Card == "" {
		return nil, errors.New("identity: 宿主未提供见面卡")
	}
	card, err := meeting.DecodeCard(info.Card)
	if err != nil {
		return nil, err
	}
	pub, err := card.Ed25519PublicBytes()
	if err != nil {
		return nil, err
	}
	return &Identity{
		client: c, nodeID: strings.ToLower(card.NodeID), edPub: pub, powNonce: card.PowNonce,
	}, nil
}

// EnsureIdentity 复用已有统一宿主或为 dir 启动一个 yaod apphost 侧车宿主。
// 优先使用 YAO_RUNTIME 环境变量指定的外部宿主（生产上由设备统一的 yaod all 提供）。
func EnsureIdentity(dir string) (*Identity, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if rt := strings.TrimSpace(os.Getenv("YAO_RUNTIME")); rt != "" {
		if c, err := hostcore.Discover(ctx, rt); err == nil {
			return FromClient(c)
		} else {
			return nil, fmt.Errorf("identity: 指定的 YAO_RUNTIME 不可用: %w", err)
		}
	}
	home := filepath.Join(dir, "yaohost")
	rtPath := filepath.Join(home, "runtime.json")
	port := preferredUDPPort(dir)
	c, err := hostcore.EnsureLocalPort(ctx, rtPath, home, "MusicNet", port)
	if err != nil {
		return nil, err
	}
	return FromClient(c)
}

// Generate 用于测试/局部场景：在临时目录拉起一个独立宿主并返回其身份。
func Generate() (*Identity, error) {
	dir, err := os.MkdirTemp("", "musicnet-host-")
	if err != nil {
		return nil, err
	}
	return EnsureIdentity(dir)
}

func preferredUDPPort(dir string) int {
	b, err := os.ReadFile(filepath.Join(dir, "udp_port.txt"))
	if err != nil {
		return 0
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || p <= 0 || p > 65535 {
		return 0
	}
	return p
}

func (i *Identity) NodeIDHex() string {
	if i == nil {
		return ""
	}
	return i.nodeID
}

func (i *Identity) Ed25519PublicKey() []byte {
	if i == nil {
		return nil
	}
	return append([]byte(nil), i.edPub...)
}

func (i *Identity) PowNonceValue() uint64 {
	if i == nil {
		return 0
	}
	return i.powNonce
}

// SignMsg 通过宿主代签；失败返回 nil（调用方会报签名错误）。
func (i *Identity) SignMsg(msg []byte) []byte {
	if i == nil || i.client == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sig, err := i.client.SignMessage(ctx, msg)
	if err != nil {
		return nil
	}
	return sig
}

func (i *Identity) HostClient() *hostcore.Client {
	if i == nil {
		return nil
	}
	return i.client
}
