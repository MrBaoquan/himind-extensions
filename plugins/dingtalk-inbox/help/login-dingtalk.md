# 登录钉钉授权

钉钉 CLI 需要一次 OAuth 授权才能读你的数据。授权由 CLI 自己完成，插件不接触 token。

## 什么时候用

- 清单采集提示 `DINGTALK_AUTH_REQUIRED`。
- 换了企业 / 账号，或长期未使用导致授权过期。
- 首次安装本插件。

## 怎么做

1. 查环境：调用 `dingtalk.environment.status`。
   - 缺 Node：让用户安装 Node.js 后重试。
   - 缺 dws：给出 `npm install -g dingtalk-workspace-cli`，装完再查一次。
   - 已登录：直接结束，不必重复授权。
2. 发起授权：调用 `dingtalk.auth.start`。
   - 返回 `state: pending` 与一个 `url`。**把 url 原样给用户**，不要改写、不要补全、不要凭经验猜。
   - 返回 `state: done`：说明已经登录过，直接结束。
3. 用户在浏览器完成授权后，调用 `dingtalk.auth.status` 确认。
   - `authenticated: true` 即完成。
   - `login.state: failed` 时把 `login.message`（CLI 日志末行）给用户；必要时让用户重试。
4. 用户想放弃时调用 `dingtalk.auth.cancel`，避免后台留一个等待回调的进程。

## 边界

- 不索取账号密码，不读取、不打印、不保存 token 或 cookie。
- 不对授权链接做任何形式的改写或拼接。
- 一次只允许一个进行中的授权流程；重复发起会先取消旧的。
- 授权失败不要反复自动重试，把原因说清楚交给用户决定。

## 常见情况

- 链接打不开：确认浏览器与本机在同一台机器（回调指向 127.0.0.1）。
- 浏览器显示授权成功但状态仍是未登录：等几秒再查；仍不行就重新发起一次。
