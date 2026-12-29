package tssh

import (
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"

	"trzsz-ssh/internal/configfile"
)

func (p *sshPrompt) reorderHost(direction int) {
	target := p.cursor + direction
	if p.currentHost() == nil || target < 0 || target >= len(p.visible) {
		return
	}
	if p.config == nil || p.config.configPath == "" {
		p.notice = "没有可保存主机顺序的配置路径"
		return
	}
	host, neighbor := p.currentHost(), p.visible[target]
	from, to := slices.Index(p.hosts, host), slices.Index(p.hosts, neighbor)
	if from < 0 || to < 0 {
		return
	}
	doc, err := p.config.document()
	var updated *tsshConfig
	if err == nil {
		var content []byte
		content, err = configfile.EditHosts(doc.original, func(hosts *yaml.Node) error {
			i, j := doc.index(host.Alias), doc.index(neighbor.Alias)
			if i < 0 || j < 0 {
				return fmt.Errorf("主机不存在")
			}
			hosts.Content[i], hosts.Content[j] = hosts.Content[j], hosts.Content[i]
			return nil
		})
		if err == nil {
			updated, err = doc.save(content, p.config.home)
		}
	}
	if err != nil {
		p.notice = "保存主机顺序失败：" + err.Error()
		return
	}
	p.hosts[from], p.hosts[to] = p.hosts[to], p.hosts[from]
	updated.loadHosts.Do(func() { updated.allHosts = p.hosts })
	userConfig, p.config = updated, updated
	p.detailCache = nil
	p.visible[p.cursor], p.visible[target] = p.visible[target], p.visible[p.cursor]
	p.cursor = target
	p.notice = "已保存主机顺序：" + host.Alias
}
