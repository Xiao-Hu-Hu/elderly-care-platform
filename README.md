# 老年人社区服务与关怀平台

当前项目已拆分为两个 Web 入口，共享同一套 MySQL / Redis / 业务数据：

- 公共端：`http://localhost:8080`
  供家属、社工、志愿者访问
- 管理员端：`http://localhost:9000`
  仅供 `admin` 角色访问

## 技术栈

- `Gin`：路由、模板渲染、表单处理
- `Gorm`：MySQL 持久化
- `go-redis`：可选缓存

## 默认数据库配置

- 主机：`127.0.0.1`
- 端口：`3306`
- 用户：`root`
- 密码：`123456`
- 数据库：`elderly-care`

程序启动时会自动创建数据库并执行 `AutoMigrate`。

## 启动

先确认本地 MySQL 可用，然后执行：

```bash
go run .
```

启动后访问：

```text
公共端:   http://localhost:8080
管理员端: http://localhost:9000
```

## 可选环境变量

```bash
APP_ADDR=:8080
ADMIN_ADDR=:9000
MYSQL_HOST=127.0.0.1
MYSQL_PORT=3306
MYSQL_USER=root
MYSQL_PASSWORD=123456
MYSQL_DATABASE=elderly-care
REDIS_ADDR=127.0.0.1:6379
REDIS_PASSWORD=
JWT_SECRET=elderly-care-platform-dev-secret
JWT_EXPIRE_HOURS=72
```

## 当前能力

- 家属端查看绑定老人、关怀计划、服务工单和提醒
- 社工/志愿者提交走访记录，并对自己负责的工单发起状态变更申请
- 管理员端查看：
  - 家属绑定老人的总数和按家属分组的明细
  - 员工总数、员工详情及其负责工单
  - 全量社工/志愿者走访记录
- 管理员审批社工和志愿者的工单流转申请
- 管理员手动发布风险提示
- 工单超期时自动生成提醒

## 默认演示账号

默认密码均为：`123456`

- 管理员：`13800000001`
- 社工：`13800000002`
- 志愿者：`13800000003`
- 家属：`13800000004`
