package config

import (
	"reflect"

	"github.com/urfave/cli/v3"
)

var generatedFlags = map[cli.Flag]schemaField{}

func Flags() []cli.Flag {
	var flags []cli.Flag
	walkSchema(reflect.ValueOf(defaultConfig), "", "", func(field schemaField) {
		if field.FlagName == "" {
			return
		}
		flag := &cli.StringFlag{
			Name:        field.FlagName,
			Usage:       field.Usage,
			Category:    field.Category,
			DefaultText: field.Default,
		}
		generatedFlags[flag] = field
		flags = append(flags, flag)
	})
	return flags
}

func flagValues(cmd *cli.Command) map[string]any {
	values := make(map[string]any)
	for _, command := range cmd.Lineage() {
		for _, flag := range command.Flags {
			if field, ok := generatedFlags[flag]; ok && command.IsSet(field.FlagName) {
				values[field.Key] = command.String(field.FlagName)
			}
		}
	}
	return values
}
