export const pageSize = 20;
export const timeOptions = [
  { title: "全部时间", value: "0", icon: "clock" },
  { title: "最近 24 小时", value: "1", icon: "clock" },
  { title: "最近 7 天", value: "7", icon: "clock" },
  { title: "最近 30 天", value: "30", icon: "clock" },
];

export const auditStates = {
  queued: "排队中", running: "执行中", succeeded: "成功", error: "失败",
};
