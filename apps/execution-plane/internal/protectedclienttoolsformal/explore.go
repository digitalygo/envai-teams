package protectedclienttoolsformal

import "slices"

type exploration struct {
	states, edges, changes, stutters, maxDepth int
	changed                                    map[action]int
	violation                                  string
	trace                                      []action
	before, after                              state
}

type visit struct {
	state         state
	via           action
	parent, depth int
}

func explore(initial state, transition func(state, action) state) exploration {
	inputs := allInputs()
	seen := map[state]bool{initial: true}
	queue := []visit{{state: initial, parent: -1}}
	result := exploration{states: 1, changed: make(map[action]int)}
	for head := 0; head < len(queue); head++ {
		node := queue[head]
		for _, in := range inputs {
			next := transition(node.state, in)
			result.edges++
			if rule := checkEdge(node.state, in, next); rule != "" {
				result.violation, result.before, result.after = rule, node.state, next
				result.trace = counterexample(queue, head, in)
				return result
			}
			if next == node.state {
				result.stutters++
				continue
			}
			result.changes++
			result.changed[in]++
			if !seen[next] {
				seen[next] = true
				queue = append(queue, visit{state: next, via: in, parent: head, depth: node.depth + 1})
				result.states++
				result.maxDepth = max(result.maxDepth, node.depth+1)
			}
		}
	}
	return result
}

func counterexample(queue []visit, head int, rejected action) []action {
	trace := []action{rejected}
	for i := head; queue[i].parent >= 0; i = queue[i].parent {
		trace = append(trace, queue[i].via)
	}
	slices.Reverse(trace)
	return trace
}
