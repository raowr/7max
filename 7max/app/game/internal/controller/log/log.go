package log

import (
	"context"
	v1 "game/api/log_game/v1"
	"time"

	"github.com/gogf/gf/contrib/registry/etcd/v2"
	"github.com/gogf/gf/contrib/rpc/grpcx/v2"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gctx"
)

func SendLog(logInfo LogInfo) {
	if LogChan == nil {
		return
	}
	select {
	case LogChan <- logInfo:
	default:
		g.Log().Warningf(context.Background(), "LogChan 已满，丢弃日志: %+v", logInfo)
	}
}
func GetLogChan() {
	ctx, cancel = context.WithCancel(context.Background())
	LogChan = make(chan LogInfo, 100)
	grpcx.Resolver.Register(etcd.New("127.0.0.1:2379"))

	conn := grpcx.Client.MustNewGrpcClientConn("7max_log_service")
	logClient = v1.NewLogGameClient(conn)

	go func() {
		for {
			select {
			case <-ctx.Done():
				g.Log().Infof(context.Background(), "日志异步任务通道收到退出信号，正在清理...")
				return
			case logInfo, ok := <-LogChan:
				if !ok {
					return
				}
				sendLogToService(logInfo)
			}
		}
	}()
}

// ShutdownLog 关闭日志系统
func ShutdownLog() {
	if cancel != nil {
		cancel()
	}
}

// sendLogToService 发送日志到 log-service
func sendLogToService(logInfo LogInfo) {
	// ctx := gctx.New()
	// conn := grpcx.Client.MustNewGrpcClientConn("log-service")
	// client := v1.NewLogGameClient(conn)

	ctx, cancel := context.WithTimeout(gctx.New(), 2*time.Second)
	defer cancel()

	req := &v1.SendLogReq{
		RoomID:     logInfo.RoomID,
		Type:       int32(logInfo.Type),
		Status:     int32(logInfo.Status),
		UserID:     logInfo.UserID,
		Point:      logInfo.Point,
		Action:     logInfo.Action,
		Remain:     logInfo.Remain,
		OutCardIds: logInfo.OutCardIds,
		Text:       logInfo.Text,
	}

	_, err := logClient.SendLog(ctx, req)
	if err != nil {
		g.Log().Error(ctx, err)
		return
	}
	g.Log().Debug(ctx, "Log sent successfully")
}
