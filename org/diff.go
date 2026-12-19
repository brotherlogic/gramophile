package org

import (
	"sort"

	pb "github.com/brotherlogic/gramophile/proto"
)

// ComputeSlotMoves compares start and end snapshots and returns moves for records
// whose physical slot (Unit) or shelf (Space) has changed. Intra-slot index shifts
// are explicitly ignored.
func ComputeSlotMoves(start, end *pb.OrganisationSnapshot) []*pb.Move {
	if start == nil || end == nil {
		return nil
	}

	endMap := make(map[int64]*pb.Placement)
	for _, p := range end.GetPlacements() {
		if p != nil {
			endMap[p.GetIid()] = p
		}
	}

	var moves []*pb.Move
	seen := make(map[int64]bool)
	for _, startP := range start.GetPlacements() {
		if startP == nil {
			continue
		}
		iid := startP.GetIid()
		if seen[iid] {
			continue
		}
		seen[iid] = true

		if endP, ok := endMap[iid]; ok && endP != nil {
			if startP.GetUnit() != endP.GetUnit() || startP.GetSpace() != endP.GetSpace() {
				moves = append(moves, &pb.Move{
					Start: startP,
					End:   endP,
				})
			}
		}
	}

	return moves
}

func topologicalSortBySlot[T any](items []T, getStart, getEnd func(T) (SlotKey, bool)) []T {
	n := len(items)
	if n <= 1 {
		res := make([]T, n)
		copy(res, items)
		return res
	}

	starts := make([]SlotKey, n)
	hasStart := make([]bool, n)
	ends := make([]SlotKey, n)
	hasEnd := make([]bool, n)
	for i, item := range items {
		starts[i], hasStart[i] = getStart(item)
		ends[i], hasEnd[i] = getEnd(item)
	}

	// Build dependency graph:
	// Item Y must precede Item X if Y.StartSlot matches X.EndSlot,
	// ensuring destination slots are vacated before incoming records arrive.
	adj := make([][]int, n)
	inDegree := make([]int, n)

	for y := 0; y < n; y++ {
		if !hasStart[y] {
			continue
		}
		for x := 0; x < n; x++ {
			if y == x || !hasEnd[x] {
				continue
			}
			if starts[y] == ends[x] {
				adj[y] = append(adj[y], x)
				inDegree[x]++
			}
		}
	}

	// Kahn's algorithm
	var queue []int
	for i := 0; i < n; i++ {
		if inDegree[i] == 0 {
			queue = append(queue, i)
		}
	}

	ordered := make([]T, 0, n)
	visited := make([]bool, n)

	for len(queue) > 0 {
		// Sort queue by StartSlot.Unit ascending for deterministic tie-breaking
		sort.SliceStable(queue, func(a, b int) bool {
			unitA := int32(0)
			if hasStart[queue[a]] {
				unitA = starts[queue[a]].Unit
			}
			unitB := int32(0)
			if hasStart[queue[b]] {
				unitB = starts[queue[b]].Unit
			}
			return unitA < unitB
		})

		curr := queue[0]
		queue = queue[1:]

		ordered = append(ordered, items[curr])
		visited[curr] = true

		for _, next := range adj[curr] {
			inDegree[next]--
			if inDegree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}

	// Detect dependency cycles: any node not visited is part of or blocked by a cycle
	if len(ordered) < n {
		var cycleIndices []int
		for i := 0; i < n; i++ {
			if !visited[i] {
				cycleIndices = append(cycleIndices, i)
			}
		}

		// Resolve cycle members by sorting them by StartSlot.Unit ascending
		sort.SliceStable(cycleIndices, func(a, b int) bool {
			unitA := int32(0)
			if hasStart[cycleIndices[a]] {
				unitA = starts[cycleIndices[a]].Unit
			}
			unitB := int32(0)
			if hasStart[cycleIndices[b]] {
				unitB = starts[cycleIndices[b]].Unit
			}
			return unitA < unitB
		})

		for _, idx := range cycleIndices {
			ordered = append(ordered, items[idx])
		}
	}

	return ordered
}

// OrderSlotMoves orders moves topologically such that destination slots are vacated
// before incoming records arrive (Move Y precedes Move X if Y.Start matches X.End).
// Any dependency cycles are detected and resolved by sorting cycle members by Start.Unit ascending.
func OrderSlotMoves(moves []*pb.Move) []*pb.Move {
	return topologicalSortBySlot(
		moves,
		func(m *pb.Move) (SlotKey, bool) {
			if m.GetStart() == nil {
				return SlotKey{}, false
			}
			return SlotKey{Space: m.GetStart().GetSpace(), Unit: m.GetStart().GetUnit()}, true
		},
		func(m *pb.Move) (SlotKey, bool) {
			if m.GetEnd() == nil {
				return SlotKey{}, false
			}
			return SlotKey{Space: m.GetEnd().GetSpace(), Unit: m.GetEnd().GetUnit()}, true
		},
	)
}
