package config

import (
	"fmt"
	"math"
	"path"
	"strconv"
	"strings"
)

func validateTargets(certificates []Certificate) error {
	var targets []Target
	for certificateIndex, certificate := range certificates {
		names := make(map[string]bool)
		for targetIndex, target := range certificate.Deploy {
			if !safeName.MatchString(target.Name) || names[target.Name] {
				return fmt.Errorf("certificate %d target %d: invalid or duplicate name", certificateIndex+1, targetIndex+1)
			}
			names[target.Name] = true
			if len(target.Labels) == 0 {
				return fmt.Errorf("deployment targets require at least one label")
			}
			for key, value := range target.Labels {
				if key == "" || strings.ContainsAny(key, "=\x00\r\n") || strings.ContainsAny(value, "\x00\r\n") {
					return fmt.Errorf("deployment label is invalid")
				}
			}
			if len(target.Files) == 0 {
				return fmt.Errorf("deployment targets require at least one file")
			}
			var paths []string
			for kind, file := range target.Files {
				switch kind {
				case "cert", "chain", "fullchain", "key", "pem":
				default:
					return fmt.Errorf("deployment file type is invalid")
				}
				if !path.IsAbs(file.Path) || file.Path == "/" || path.Clean(file.Path) != file.Path || strings.ContainsAny(file.Path, "\\\x00\r\n") {
					return fmt.Errorf("deployment file must have an absolute clean Linux path")
				}
				if file.Mode > 0777 || file.UID < 0 || file.GID < 0 || int64(file.UID) >= math.MaxUint32 || int64(file.GID) >= math.MaxUint32 {
					return fmt.Errorf("deployment file permissions or ownership are invalid")
				}
				for _, previous := range paths {
					if pathsOverlap(previous, file.Path) {
						return fmt.Errorf("deployment target contains overlapping file paths")
					}
				}
				paths = append(paths, file.Path)
			}
			for _, command := range target.Commands {
				if len(command) == 0 || command[0] == "" {
					return fmt.Errorf("deployment command requires an executable")
				}
				for _, argument := range command {
					if strings.ContainsRune(argument, '\x00') {
						return fmt.Errorf("deployment command contains an invalid argument")
					}
				}
			}
			if !validExecUser(target.ExecUser) {
				return fmt.Errorf("deployment exec_user is invalid")
			}
			for _, previous := range targets {
				if exclusiveLabels(previous.Labels, target.Labels) {
					continue
				}
				for _, priorFile := range previous.Files {
					for _, currentFile := range target.Files {
						if pathsOverlap(priorFile.Path, currentFile.Path) {
							return fmt.Errorf("deployment rules may match the same container and have overlapping file paths")
						}
					}
				}
			}
			targets = append(targets, target)
		}
	}
	return nil
}

func pathsOverlap(first, second string) bool {
	return first == second || strings.HasPrefix(first, second+"/") || strings.HasPrefix(second, first+"/")
}

func exclusiveLabels(first, second map[string]string) bool {
	for key, value := range first {
		if other, exists := second[key]; exists && other != value {
			return true
		}
	}
	return false
}

func validExecUser(user string) bool {
	if user == "" {
		return true
	}
	parts := strings.Split(user, ":")
	if len(parts) > 2 {
		return false
	}
	for _, part := range parts {
		if part == "" || strings.HasPrefix(part, "-") || !safeName.MatchString(part) {
			return false
		}
		if part[0] >= '0' && part[0] <= '9' {
			value, err := strconv.ParseUint(part, 10, 32)
			if err != nil || value >= math.MaxUint32 {
				return false
			}
		}
	}
	return true
}
