在https://github.com/jmwample/mp-quic/tree/conext17-1/ 进行二次修改，在原有的示例代码中实现 1、C/S传输文件 2、实时记录网络指标 3、实时计算吞吐量、丢包率、重传率【未完成】

目前客户端和服务端使用的go version分别是1.21 和1.20

一、C/S传输文件

1、解决遗留问题：这个repo的默认TLS证书是2017年生成的测试证书，现在已经过期9年了，所以QUIC只能跑一半，握手基本完成，但被go TLS层拦截

这个仓库的 `example/main.go` 本质是：

> HTTP over QUIC (h2quic)

在example\client.go文件中修改

将

```
hclient := &http.Client{
    Transport: &h2quic.RoundTripper{QuicConfig: quicConfig},
}
```

改为

```
tr := &h2quic.RoundTripper{
		QuicConfig: quicConfig,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
		},
	}

	hclient := &http.Client{
		Transport: tr,
	}

```

并添加import "crypto/tls"



2、使用 example里的示例传输文件

作为server的main.go文件里有

```
// accept file uploads and return the MD5 of the uploaded file
	// maximum accepted file size is 1 GB
	http.HandleFunc("/demo/upload", func(w http.ResponseWriter, r *http.Request) {
```

这段代码表示server期望收到**multipart/form-data** 格式的 **HTTP POST** 请求，所以client不能使用GET

改为

```
读取文件
        ↓
构造 multipart/form-data
        ↓
POST 到 /demo/upload
        ↓
server 的 FormFile("uploadfile") 接收
```

3、修改完client后目前的过程是

```
客户端发送文件
        ↓
FormFile() 获取上传文件
        ↓
读到内存 b[]
        ↓
计算 MD5
        ↓
返回 MD5 给客户端
        ↓
函数结束
```

4、server并不会保存文件

所以将server修改为

```
客户端发送文件
        ↓
server 接收
        ↓
一边接收一边写磁盘(io.Copy)
        ↓
同时统计接收字节数
        ↓
记录接收完成时间
        ↓
返回 OK
```



**运行：**

server：cd example

`go run main.go -bind 0.0.0.0:7701`

client：cd example/client

`go run main.go -m -f log.txt https://10.154.32.138:7701/demo/upload`



二、添加日志

1、添加这几个网络指标 internal/protocol/metrics.go

```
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

	// 累计重传次数
	Retrans uint64

	// 累计丢包次数
	Losses uint64
}

```

2、在ackhandler/sent_packet_handler.go中维护所有指标

1）修改sentPacketHandler结构体，添加

```
packets         uint64
retransmissions uint64
losses          uint64

// ===== Metrics =====
ackedBytes protocol.ByteCount
metricsChan chan<- protocol.PathMetrics
pathID      protocol.PathID
// ===================
```

其中metricsChan用于发送指标给 session

相应的在NewSentPacketHandler()返回的结构体时增加内容

2）修改 onPacketAcked()

```
// 新增
    h.ackedBytes += packetElement.Value.Length //多少 Byte 已经真正送达。
```

detectLostPackets()这个函数有loss的维护

DequeuePacketForRetransmission()这个函数有重传的retransmissions的维护

3）在ReceivedAck()中进行上报

在h.updateLossDetectionAlarm()后加：

```
if h.metricsChan != nil {
    m := protocol.PathMetrics{
        PathID:     h.pathID,
        Timestamp:  time.Now().UnixNano(),
        RTT:        h.rttStats.SmoothedRTT(),
        AckedBytes: h.ackedBytes,
        Retrans:    h.retransmissions,
        Losses:     h.losses,
    }

    select {
    case h.metricsChan <- m:
    default:
    }
}
```

3、path.go

它的作用就是把session创建好的metricsChan和当前的pathID传递给sentPacketHandler

在setup函数里调用了ackhandler.NewSentPacketHandler函数，增加输入参数

```
sentPacketHandler := ackhandler.NewSentPacketHandler(p.rttStats, cong, p.onRTO, p.pathID, p.sess.metricsChan)
```

4、session.go 日志汇总，创建 metricsChan、启动线程、接收path上报的数据、写入log

1）结构体增加metricsChan

```
metricsChan chan protocol.PathMetrics
```

然后在setup()上初始化metricsChan

2）run函数里启动日志线程

```
 go s.runMetricsLogger()
```

3)新增 runMetricsLogger()函数

```
func (s *session) runMetricsLogger() {

	f, err := os.OpenFile(
		"metrics.log",
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0644,
	)
	if err != nil {
		log.Printf("open metrics.log failed: %v", err)
		return
	}
	defer f.Close()

	for {

		select {

		case m, ok := <-s.metricsChan:

			if !ok {
				return
			}

			line := fmt.Sprintf(
				"%d %d %d %d %d %d\n",
				m.Timestamp,
				m.PathID,
				int64(m.RTT),
				uint64(m.AckedBytes),
				m.Retrans,
				m.Losses,
			)

			_, _ = f.WriteString(line)

		case <-s.closeChan:
			return
		}
	}
}
```

三、实时计算吞吐量、重传率、丢包率【未完成】

在上述的网络指标再增加3个计算值

```
PathID
Timestamp
RTT(us)
SentBytes
Losses
Retrans
Throughput(Mbps)
LossRate(%)
RetransRate(%)
```

目前 `metricsChan` 的数据是在**每收到一个 ACK**时发送一次。ACK 到达频率很高（可能每几百微秒甚至几十微秒一次），因此：吞吐量会剧烈波动；丢包率和重传率大多数时间为 0；日志文件也会非常大。

使用定时器，每隔固定时间统计一次
