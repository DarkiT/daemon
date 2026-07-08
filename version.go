package service

import (
	"errors"
	"strconv"
	"strings"
)

// versionAtMost will return true if the provided version is less than or equal to max.
func versionAtMost(version, maxVersion []int) (bool, error) {
	if comp, err := versionCompare(version, maxVersion); err != nil {
		return false, err
	} else if comp == 1 {
		return false, nil
	}
	return true, nil
}

// versionCompare take to versions split into integer arrays and attempts to compare them
// An error will be returned if there is an array length mismatch.
// Return values are as follows
// -1 - v1 is less than v2
// 0  - v1 is equal to v2
// 1  - v1 is greater than v2.
func versionCompare(v1, v2 []int) (int, error) {
	if len(v1) != len(v2) {
		return 0, errors.New("version length mismatch")
	}

	for idx, v2S := range v2 {
		v1S := v1[idx]
		if v1S > v2S {
			return 1, nil
		}

		if v1S < v2S {
			return -1, nil
		}
	}
	return 0, nil
}

// parseVersion will parse any integer type version separated by periods.
// This does not fully support semver style versions.
func parseVersion(v string) []int {
	// 按实际分段数分配切片，避免固定长度 3 时遇到 4 段及以上版本号（如 "1.2.3.4"）
	// 写 version[3] 越界 panic。分段数即为返回切片长度，3 段场景行为保持不变。
	parts := strings.Split(v, ".")
	version := make([]int, len(parts))

	for idx, vStr := range parts {
		vS, err := strconv.Atoi(vStr)
		if err != nil {
			return nil
		}
		version[idx] = vS
	}

	return version
}
