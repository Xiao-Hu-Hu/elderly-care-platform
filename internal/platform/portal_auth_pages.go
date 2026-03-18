package platform

import "github.com/gin-gonic/gin"

func (s *Server) loginPageData(flash, popup string) PageData {
	data := PageData{
		Flash: flash,
		Popup: popup,
	}
	if s.mode == PortalAdmin {
		data.Title = "管理员端登录"
		data.PortalName = "管理员端"
		data.PortalHeadline = "登录管理员管理端"
		data.PortalIntro = "管理员端负责工单审批、风险提醒发布、家属与员工总览，以及全量走访记录查看。"
		data.PortalHint = "该入口仅允许 admin 角色登录。"
		return data
	}

	data.Title = "平台登录"
	data.PortalName = "公共端"
	data.PortalHeadline = "登录老年人社区服务与关怀平台"
	data.PortalIntro = "公共端提供家属、社工和志愿者三类角色访问。管理员请改用 9000 端口登录。"
	data.PortalHint = "内置演示账号默认密码为 123456。"
	data.ShowRegister = true
	return data
}

func (s *Server) registerPageData(flash string) PageData {
	return PageData{
		Title:          "注册平台账号",
		PortalName:     "公共端",
		PortalHeadline: "创建平台账号",
		PortalIntro:    "可注册角色为家属、社工和志愿者。管理员账号不开放自助注册。",
		PortalHint:     "手机号必须唯一，密码不少于 6 位。",
		Flash:          flash,
		ShowRegister:   true,
	}
}

func (s *Server) renderLoginPage(c *gin.Context, status int, flash string) {
	data := s.loginPageData(flash, c.Query("popup"))
	c.HTML(status, "login.gohtml", data)
}
