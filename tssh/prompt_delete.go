package tssh

import (
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"

	"trzsz-ssh/internal/configfile"
)

func (p *sshPrompt) openDeleteDialog() {
	p.notice = ""
	if p.currentHost() == nil {
		p.notice = "请先选择要删除的主机"
		return
	}
	if p.config == nil || p.config.configPath == "" {
		p.notice = "没有可写的主配置路径"
		return
	}
	doc, err := p.config.document()
	if err != nil {
		p.notice = "打开配置失败：" + err.Error()
		return
	}
	alias := p.currentHost().Alias
	index := doc.index(alias)
	if index < 0 {
		p.notice = "主机不存在"
		return
	}
	p.confirmDialog = &confirmationDialog{
		title: "删除主机？", action: "删除",
		details:   []string{"主机：" + alias, "文件：" + doc.path},
		message:   "此操作不可撤销。将删除主机及其保存的密码和登录应答，保留模板。",
		onConfirm: func() error { return p.deleteHost(doc, index, alias) },
	}
}

func (p *sshPrompt) deleteHost(doc *hostConfigDocument, index int, alias string) error {
	content, err := configfile.EditHosts(doc.original, func(hosts *yaml.Node) error {
		hosts.Content = slices.Delete(hosts.Content, index, index+1)
		return nil
	})
	var refreshed *tsshConfig
	if err == nil {
		refreshed, err = doc.save(content, p.config.home)
	}
	if err != nil {
		return fmt.Errorf("删除失败：%w", err)
	}
	cursor := p.cursor
	userConfig, p.config = refreshed, refreshed
	p.hosts = getAllHosts()
	p.detailCache = nil
	p.filterHosts()
	p.cursor = max(0, min(cursor, len(p.visible)-1))
	p.detailFocus = false
	p.notice = "已删除：" + alias
	return nil
}
