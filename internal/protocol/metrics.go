package protocol

import "time"

// PathMetrics 保存每条 Path 的网络性能指标
type PathMetrics struct {

	// 路径编号（0、1、2...）
	PathID PathID

	// 日志时间（UnixNano）
	Timestamp int64

	// 平滑 RTT（用于时延分析）
	RTT time.Duration

	// 已成功 ACK 的累计字节数（用于计算吞吐量）
	AckedBytes ByteCount

	AckedPackets uint64

	// 累计重传次数
	Retrans uint64

	// 累计丢包次数
	Losses uint64
}
