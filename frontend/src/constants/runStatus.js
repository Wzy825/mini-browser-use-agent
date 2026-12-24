// 任务状态与中文名称的映射
export const RUN_STATUS_LABELS = {
    pending: '启动中',
    running: '运行中',
    paused: '已暂停',
    blocked: '执行受阻',
    interrupt: '人工中断',
    succeeded: '已完成',
    failed: '失败',
}

// 需要持续轮询的任务状态
export const POLLING_STATUSES = [
    'pending',
    'running',
    'paused',
    'blocked',
    'interrupt',
]