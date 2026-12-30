// Package stun 实现最小 STUN 客户端（RFC 5389 子集），
// 用于探测本机 UDP socket 在 NAT 上的公网映射（为 UDP 打洞做准备）。
//
// 与 Python 参考实现 reference-py/yao/stun.py 行为一致：
// 只发 Binding Request，解析 XOR-MAPPED-ADDRESS（退回 MAPPED-ADDRESS）。
package stun

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
)

const magicCookie = 0x2112A442

const (
	bindingRequest  = 0x0001
	bindingResponse = 0x0101
	attrXORAddress  = 0x0020
	attrMappedAddr  = 0x0001
	familyIPv4      = 0x01
	familyIPv6      = 0x02
)

// ExternalAddr 是一次 STUN 探测的结果。
type ExternalAddr struct {
	IP     net.IP
	Port   int
	Server string
	RTT    time.Duration
}

// String 返回 "udp/host:port" 形式（v6 带方括号）。
func (a *ExternalAddr) String() string {
	return net.JoinHostPort(a.IP.String(), fmt.Sprint(a.Port))
}

// IsV6 报告是否 IPv6 地址。
func (a *ExternalAddr) IsV6() bool { return a.IP.To4() == nil }

var errBadResponse = errors.New("stun: 响应非法")

// Query 通过给定 socket 向 STUN 服务器探测公网映射。
// 必须用节点的监听 socket 发起，映射才对得上打洞用的端口。
func Query(conn *net.UDPConn, server string, timeout time.Duration) (*ExternalAddr, error) {
	ra, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		return nil, fmt.Errorf("stun: 解析服务器失败: %w", err)
	}
	txid := make([]byte, 12)
	if _, err := rand.Read(txid); err != nil {
		return nil, err
	}
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req[0:], bindingRequest)
	binary.BigEndian.PutUint32(req[4:], magicCookie)
	copy(req[8:], txid)

	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	defer func() {
		// 清 deadline（2026-10-30 审查 P2）：conn 是节点的监听 socket，
		// deadline 是 socket 级状态——不清的话超时后 recvLoop 从此
		// 永久失聪（每次 Read 都立即超时返回）。成功/失败都要清。
		_ = conn.SetReadDeadline(time.Time{})
	}()
	t0 := time.Now()
	if _, err := conn.WriteToUDP(req, ra); err != nil {
		return nil, fmt.Errorf("stun: 发送失败: %w", err)
	}
	buf := make([]byte, 2048)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			return nil, fmt.Errorf("stun: 等待响应失败: %w", err)
		}
		ip, port, perr := parseResponse(buf[:n], txid)
		if perr != nil {
			continue // 可能是别的事务的响应，继续读直到超时
		}
		return &ExternalAddr{IP: ip, Port: port, Server: server, RTT: time.Since(t0)}, nil
	}
}

// NewRequest 生成一个 Binding Request 和它的事务 ID。拆出来是为了让调用方
// 自己收发——节点共享的监听 socket 上跑着读循环，Query 直接 Read 会两边抢包。
func NewRequest() (req, txid []byte, err error) {
	txid = make([]byte, 12)
	if _, err = rand.Read(txid); err != nil {
		return nil, nil, err
	}
	req = make([]byte, 20)
	binary.BigEndian.PutUint16(req[0:], bindingRequest)
	binary.BigEndian.PutUint32(req[4:], magicCookie)
	copy(req[8:], txid)
	return req, txid, nil
}

// ParseResponse 校验事务 ID 并取出映射地址；不是这个事务的响应返回 errBadResponse。
func ParseResponse(data, txid []byte) (net.IP, int, error) {
	return parseResponse(data, txid)
}

// parseResponse 解析 Binding Response，返回映射地址。
func parseResponse(data, txid []byte) (net.IP, int, error) {
	if len(data) < 20 {
		return nil, 0, errBadResponse
	}
	if binary.BigEndian.Uint16(data[0:]) != bindingResponse {
		return nil, 0, errBadResponse
	}
	if binary.BigEndian.Uint32(data[4:]) != magicCookie {
		return nil, 0, errBadResponse
	}
	if string(data[8:20]) != string(txid) {
		return nil, 0, errBadResponse
	}
	msgLen := int(binary.BigEndian.Uint16(data[2:]))
	if 20+msgLen > len(data) {
		return nil, 0, errBadResponse
	}
	body := data[20 : 20+msgLen]
	i := 0
	for i+4 <= len(body) {
		attrType := binary.BigEndian.Uint16(body[i:])
		attrLen := int(binary.BigEndian.Uint16(body[i+2:]))
		if i+4+attrLen > len(body) {
			return nil, 0, errBadResponse // 属性越界
		}
		val := body[i+4 : i+4+attrLen]
		switch attrType {
		case attrXORAddress:
			if ip, port, ok := parseXORAddr(val, txid); ok {
				return ip, port, nil
			}
		case attrMappedAddr:
			if ip, port, ok := parsePlainAddr(val); ok {
				return ip, port, nil
			}
		}
		i += 4 + attrLen + ((4 - attrLen%4) % 4)
	}
	return nil, 0, errBadResponse
}

func parseXORAddr(val, txid []byte) (net.IP, int, bool) {
	if len(val) < 8 {
		return nil, 0, false
	}
	family := val[1]
	port := int(binary.BigEndian.Uint16(val[2:])) ^ (magicCookie >> 16)
	pad := make([]byte, 4, 16)
	binary.BigEndian.PutUint32(pad, magicCookie)
	pad = append(pad, txid...)
	switch family {
	case familyIPv4:
		if len(val) != 8 {
			return nil, 0, false
		}
		ip := make(net.IP, 4)
		for i := range ip {
			ip[i] = val[4+i] ^ pad[i]
		}
		return ip, port, true
	case familyIPv6:
		if len(val) != 20 {
			return nil, 0, false
		}
		ip := make(net.IP, 16)
		for i := range ip {
			ip[i] = val[4+i] ^ pad[i]
		}
		return ip, port, true
	}
	return nil, 0, false
}

func parsePlainAddr(val []byte) (net.IP, int, bool) {
	if len(val) < 8 {
		return nil, 0, false
	}
	port := int(binary.BigEndian.Uint16(val[2:]))
	switch val[1] {
	case familyIPv4:
		if len(val) != 8 {
			return nil, 0, false
		}
		return net.IP(append([]byte{}, val[4:8]...)), port, true
	case familyIPv6:
		if len(val) != 20 {
			return nil, 0, false
		}
		return net.IP(append([]byte{}, val[4:20]...)), port, true
	}
	return nil, 0, false
}

// DefaultServers 是公共 STUN 服务器列表（v4 与 v6 都试）。
var DefaultServers = []string{
	"stun.l.google.com:19302",
	"stun.cloudflare.com:3478",
	"stun.miwifi.com:3478",
}
