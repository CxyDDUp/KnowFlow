package reaction

import "errors"

type State struct {
	Version uint64
	Liked   bool
}

func Apply(current, incoming State) (State, int, error) {

	// 1. 非法版本
	if incoming.Version == 0 {
		return current, 0, errors.New("invalid event version")
	}

	// 2. 忽略旧消息
	if incoming.Version < current.Version {
		return current, 0, nil
	}

	// 3. 处理版本相同的情况
	if incoming.Version == current.Version {
		if incoming.Liked != current.Liked {
			return current, 0, errors.New("conflicting events with the same version")
		}
		return current, 0, nil
	}

	// 4. 处理版本更新、点赞状态未变化的情况
	if incoming.Version > current.Version && incoming.Liked == current.Liked {
		return incoming, 0, nil
	}

	// 5. 处理从未点赞到已点赞的情况
	// if incoming.Version > current.Version && incoming.Liked && !current.Liked {
	// 	return incoming, 1, nil
	// }
	if incoming.Liked == current.Liked {
		return incoming, 0, nil
	}
	// 6. 处理从已点赞到未点赞的情况
	// if incoming.Version > current.Version && !incoming.Liked && current.Liked {
	// 	return incoming, -1, nil
	// }
	if incoming.Liked {
		return incoming, 1, nil
	}

	return incoming, -1, nil
}
