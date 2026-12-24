package discovery

import (
	"encoding/binary"
	"errors"
	"net"
)

const (
	stunMagicCookie   = 0x2112A442
	stunBindingReq    = 0x0001
	stunBindingResp   = 0x0101
	stunAttrXORMapped = 0x0020
)

// STUNBindingResponse 根据一条 STUN Binding Request 生成携带
// XOR-MAPPED-ADDRESS 的 Binding Success Response；非法或非请求包返回 nil。
// 支持 IPv4 与 IPv6 的观察地址（from 即 UDP 包源地址）。
func STUNBindingResponse(req []byte, from *net.UDPAddr) []byte {
	if len(req) < 20 || from == nil || from.IP == nil {
		return nil
	}
	if binary.BigEndian.Uint16(req[0:2]) != stunBindingReq {
		return nil
	}
	if binary.BigEndian.Uint32(req[4:8]) != stunMagicCookie {
		return nil
	}
	txid := req[8:20]
	var ip []byte
	var family byte
	if v4 := from.IP.To4(); v4 != nil {
		ip = append([]byte(nil), v4...)
		family = 0x01
	} else if v6 := from.IP.To16(); v6 != nil {
		ip = append([]byte(nil), v6...)
		family = 0x02
	} else {
		return nil
	}
	valLen := 4 + len(ip) // reserved(1)+family(1)+port(2)+ip
	attrTotal := 4 + valLen
	resp := make([]byte, 20+attrTotal)
	binary.BigEndian.PutUint16(resp[0:2], stunBindingResp)
	binary.BigEndian.PutUint16(resp[2:4], uint16(attrTotal))
	binary.BigEndian.PutUint32(resp[4:8], stunMagicCookie)
	copy(resp[8:20], txid)
	// Attribute: XOR-MAPPED-ADDRESS
	binary.BigEndian.PutUint16(resp[20:22], stunAttrXORMapped)
	binary.BigEndian.PutUint16(resp[22:24], uint16(valLen))
	resp[24] = 0 // reserved
	resp[25] = family
	xport := uint16(from.Port) ^ uint16(stunMagicCookie>>16)
	binary.BigEndian.PutUint16(resp[26:28], xport)
	xorKey := make([]byte, 4+len(ip))
	binary.BigEndian.PutUint32(xorKey[0:4], stunMagicCookie)
	if family == 0x02 {
		copy(xorKey[4:], txid)
	}
	for i := range ip {
		resp[28+i] = ip[i] ^ xorKey[i]
	}
	return resp
}

// ServeSTUN 在给定 UDP 监听上响应 STUN Binding 请求，直到监听关闭。
func ServeSTUN(conn *net.UDPConn) error {
	if conn == nil {
		return errors.New("discovery: STUN 监听为空")
	}
	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		resp := STUNBindingResponse(buf[:n], from)
		if resp != nil {
			_, _ = conn.WriteToUDP(resp, from)
		}
	}
}
