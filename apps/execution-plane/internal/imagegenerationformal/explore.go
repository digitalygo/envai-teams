package imagegenerationformal

import "slices"

type exploration[S comparable] struct {
	states, edges, stutters, depth int
	violation                      string
	trace                          []string
	before, after                  S
}

type visit[S comparable] struct {
	state         S
	parent, depth int
	via           string
}

func explore[S comparable, E any](root S, inputs []string, step func(S, string) (S, E), check func(S, string, S, E) string) exploration[S] {
	seen := map[S]bool{root: true}
	queue := []visit[S]{{state: root, parent: -1}}
	result := exploration[S]{states: 1}
	for head := 0; head < len(queue); head++ {
		current := queue[head]
		for _, input := range inputs {
			next, effect := step(current.state, input)
			result.edges++
			if rule := check(current.state, input, next, effect); rule != "" {
				result.violation, result.before, result.after = rule, current.state, next
				result.trace = []string{input}
				for i := head; queue[i].parent >= 0; i = queue[i].parent {
					result.trace = append(result.trace, queue[i].via)
				}
				slices.Reverse(result.trace)
				return result
			}
			if next == current.state {
				result.stutters++
			}
			if !seen[next] {
				seen[next] = true
				result.states++
				result.depth = max(result.depth, current.depth+1)
				queue = append(queue, visit[S]{next, head, current.depth + 1, input})
			}
		}
	}
	return result
}
