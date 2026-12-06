package room

import (
	"context"
	"encoding/json"
	"game_user/internal/consts"
	"game_user/internal/service"
	"sync"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gtimer"
)

// 房间心跳单例注册表：保证同一房间在本进程内只启动一个心跳定时器。
// 兼容 enter / action 两套入口以及从缓存反序列化产生的多个房间实例。
var (
	heartbeatMu    sync.Mutex
	heartbeatRooms = make(map[string]struct{})
)

// StartHeartbeat 启动房间心跳。幂等：同一房间重复调用只会启动一个定时器。
// 有在线连接时每 GetHeartbeatInterval() 推送一次心跳并续期房间缓存 TTL；
// 检测到无在线连接时自动停止，让房间 TTL 自然过期。
func (room *Room) StartHeartbeat() {
	if room.ID == "" {
		return
	}
	heartbeatMu.Lock()
	if _, ok := heartbeatRooms[room.ID]; ok {
		heartbeatMu.Unlock()
		return
	}
	heartbeatRooms[room.ID] = struct{}{}
	heartbeatMu.Unlock()

	room.mutex.Lock()
	if room.HeartbeatTimer != nil {
		room.mutex.Unlock()
		return
	}
	t := gtimer.New()
	t.AddSingleton(ctx, GetHeartbeatInterval(), room.HeartbeatLoop)
	room.HeartbeatTimer = t
	room.mutex.Unlock()
	g.Log().Infof(ctx, "房间 %s 心跳已启动，间隔 %v", room.ID, GetHeartbeatInterval())
}

// StopHeartbeat 停止房间心跳定时器，并从注册表移除（允许后续重新启动）。
func (room *Room) StopHeartbeat() {
	heartbeatMu.Lock()
	delete(heartbeatRooms, room.ID)
	heartbeatMu.Unlock()

	room.mutex.Lock()
	t := room.HeartbeatTimer
	room.HeartbeatTimer = nil
	room.mutex.Unlock()
	if t != nil {
		t.Close()
		g.Log().Infof(ctx, "房间 %s 心跳已停止", room.ID)
	}
}

// StartHeartbeatByID 用于没有内存房间实例的场景（如连接恢复）：
// 从缓存加载房间信息，确保该房间心跳处于运行状态。
func StartHeartbeatByID(roomID string) {
	if roomID == "" {
		return
	}
	heartbeatMu.Lock()
	_, running := heartbeatRooms[roomID]
	heartbeatMu.Unlock()
	if running {
		return
	}
	roomBytes := service.Cache().Get(ctx, consts.RoomInfoPrefix+roomID).Bytes()
	if roomBytes == nil {
		return
	}
	var r Room
	if err := json.Unmarshal(roomBytes, &r); err != nil {
		return
	}
	r.StartHeartbeat()
}

// HeartbeatLoop 心跳回调：
//  1. 从缓存读取最新房间（避免使用可能过期的内存副本）
//  2. 判断房间内是否有在线连接
//  3. 有：用 EXPIRE 续期房间缓存 TTL
//  4. 无：停止心跳，让 TTL 自然过期
func (room *Room) HeartbeatLoop(_ context.Context) {
	roomBytes := service.Cache().Get(ctx, consts.RoomInfoPrefix+room.ID).Bytes()
	if roomBytes == nil {
		g.Log().Infof(ctx, "房间 %s 缓存已不存在，停止心跳", room.ID)
		room.StopHeartbeat()
		return
	}
	var latest Room
	if err := json.Unmarshal(roomBytes, &latest); err != nil {
		g.Log().Errorf(ctx, "房间 %s 心跳反序列化失败: %v", room.ID, err)
		return
	}

	if !room.hasOnlineConnection(&latest) {
		g.Log().Infof(ctx, "房间 %s 无在线连接，停止心跳", room.ID)
		room.StopHeartbeat()
		return
	}

	ttl := GetRoomTTL()
	if _, err := g.Redis().Expire(ctx, consts.RoomInfoPrefix+room.ID, int64(ttl.Seconds())); err != nil {
		g.Log().Errorf(ctx, "房间 %s 心跳续期 TTL 失败: %v", room.ID, err)
	}
}

// hasOnlineConnection 判断房间内是否存在在线的人类连接。
// 优先使用外部注入的回调（enter 注入内存+redis 联合判断，action 走默认），
// 默认查 redis online:{userName} 键（gate-service 维护，存在即在线）。
func (room *Room) hasOnlineConnection(latest *Room) bool {
	if room.HasOnlineConnection != nil {
		return room.HasOnlineConnection(latest)
	}
	for _, p := range latest.Players {
		if p.Type != Human || p.UserName == "" {
			continue
		}
		if service.Cache().Get(ctx, consts.OnlinePrefix+p.UserName).Bytes() != nil {
			return true
		}
	}
	return false
}
