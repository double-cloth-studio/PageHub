package desired

import (
	"errors"
	"gopkg.in/yaml.v3"
)

// EditApp 仅改目标条目。其余应用、平台入口及注释沿用原始文档。
func EditApp(data []byte, app App) (Config, []byte, error) {
	var doc yaml.Node
	old, err := decode(data, &doc)
	if err != nil {
		return Config{}, nil, err
	}
	apps := field(doc.Content[0], "apps")
	if apps.Tag == "!!null" {
		*apps = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	}
	var entry yaml.Node
	if err = entry.Encode(app); err != nil {
		return Config{}, nil, err
	}
	index := -1
	for i, a := range old.Apps {
		if a.ID == app.ID {
			if a.Deployment.Driver != app.Deployment.Driver || a.Deployment.Project != app.Deployment.Project || a.Persistence != app.Persistence || a.Source.Repository != app.Source.Repository {
				return Config{}, nil, errors.New("切换工程或持久化配置需要单独迁移")
			}
			index = i
			break
		}
	}
	if index < 0 {
		apps.Content = append(apps.Content, &entry)
	} else {
		apps.Content[index] = &entry
	}
	next, err := yaml.Marshal(&doc)
	if err != nil {
		return Config{}, nil, err
	}
	config, err := Decode(next)
	return config, next, err
}
