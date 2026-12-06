package room

import (
	"context"
	"game_user/internal/service"
	"time"

	"github.com/gogf/gf/v2/frame/g"
)

// 将全局变量改为函数，每次需要时重新从配置中获取
// 最大出牌时间
func GetOutCardTimeout() int {
	return g.Cfg().MustGet(context.Background(), "game.outCardTimeout").Int() //出牌最大时间
}

// 每局抽水2(单位积分) /张
func GetGameCommission() int64 {

	commValue := service.Cache().Get(context.Background(), "comm")
	return commValue.Int64()
	//return g.Cfg().MustGet(context.Background(), "game.comm").Int64() //每局抽水2
}

// 初始化玩家积分
func GetGameInitPoint() int64 {
	pointValue := service.Cache().Get(context.Background(), "point")
	return pointValue.Int64()
	//return g.Cfg().MustGet(context.Background(), "game.point").Int64() //初始化积分(玩家初始进来送的积分)
}

// 初始化玩家积分
func GetAllowedOrigin() string {
	return g.Cfg().MustGet(context.Background(), "game.allowedOrigin").String() //初始化积分(玩家初始进来送的积分)
}

// 房间缓存空闲存活时间：房间内无在线连接后多久过期清理。
// 有在线连接时由心跳定时器定期续期，因此该值仅决定"最后一个连接断开后多久房间被清理"。
func GetRoomTTL() time.Duration {
	d := g.Cfg().MustGet(context.Background(), "game.roomTTL").Duration()
	if d <= 0 {
		return 30 * time.Minute
	}
	return d
}

// 房间心跳间隔：有在线连接时每隔多久推送一次心跳并续期房间TTL
func GetHeartbeatInterval() time.Duration {
	d := g.Cfg().MustGet(context.Background(), "game.heartbeatInterval").Duration()
	if d <= 0 {
		return 10 * time.Second
	}
	return d
}
