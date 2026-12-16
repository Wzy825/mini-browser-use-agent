from collections import deque

from app.models.subgoal import SubGoal


class TaskGraphValidator:

    def validate(self, subgoals: list[SubGoal]) -> bool:
        # 1. 收集所有 SubGoal ID
        goal_ids = {
            subgoal.subgoal_id
            for subgoal in subgoals
        }

        # 2. 检查 ID 是否重复
        if len(goal_ids) != len(subgoals):
            raise ValueError("Duplicate subgoal_id")

        # 3. 检查依赖是否存在，以及是否依赖自己
        for subgoal in subgoals:
            for dependency_id in subgoal.depends_on:

                if dependency_id not in goal_ids:
                    raise ValueError(
                        f"Unknown dependency: {dependency_id}"
                    )

                if dependency_id == subgoal.subgoal_id:
                    raise ValueError(
                        f"SubGoal cannot depend on itself: "
                        f"{subgoal.subgoal_id}"
                    )

        in_degree = {}
        dependents = {}

        for subgoal in subgoals:
            goal_id = subgoal.subgoal_id

            in_degree[goal_id] = len(subgoal.depends_on)
            dependents[goal_id] = []

        for subgoal in subgoals:
            for dependency_id in subgoal.depends_on:
                dependents[dependency_id].append(
                    subgoal.subgoal_id
                )

        # 5. 将所有入度为 0 的任务加入队列
        queue = deque(
            goal_id
            for goal_id, degree in in_degree.items()
            if degree == 0
        )

        # 6. 处理任务
        processed_count = 0

        while queue:
            current = queue.popleft()
            processed_count += 1

            for dependent_id in dependents[current]:
                in_degree[dependent_id] -= 1

                if in_degree[dependent_id] == 0:
                    queue.append(dependent_id)

        # 7. 检查是否存在循环依赖
        if processed_count != len(subgoals):
            remaining_nodes = {
                goal_id
                for goal_id, degree in in_degree.items()
                if degree > 0
            }

            circular_nodes = self._find_cycles(
                subgoals,
                remaining_nodes,
            )

            raise ValueError(
                f"Circular dependency detected: {sorted(circular_nodes)}"
            )

        return True

    def _find_cycles(
        self,
        subgoals: list[SubGoal],
        remaining_nodes: set[str],
    ) -> set[str]:
        goal_map = {
            subgoal.subgoal_id: subgoal
            for subgoal in subgoals
        }

        visited = {
            node: 0
            for node in remaining_nodes
        }

        path = []
        circular_nodes = set()

        def dfs(node: str):
            visited[node] = 1
            path.append(node)

            for dependency_id in goal_map[node].depends_on:
                if dependency_id not in remaining_nodes:
                    continue

                if visited[dependency_id] == 0:
                    dfs(dependency_id)

                elif visited[dependency_id] == 1:
                    start = path.index(dependency_id)
                    circular_nodes.update(path[start:])

            visited[node] = 2
            path.pop()