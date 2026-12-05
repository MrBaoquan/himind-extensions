# 微信小程序 CI 交付

构建指定微信小程序工程，冻结候选，校验上传环境，经审批后提交微信。上传回执标记平台接收状态，体验访问需要用测试账号实测。

## 参数

- `workspace_root`：Git 工作区目录。
- `project_root`：包含 `project.config.json` 的小程序工程目录。
- `app_id`：目标小程序 AppID。
- `version`：体验版版本号。
- `description`：版本说明。
- `upload_channel`：`auto`、`ci` 或 `wechatide`。
- `package_manager`：`npm`、`pnpm` 或 `yarn`。
- `script`：构建脚本名，默认 `build`。
- `artifact_dir`：构建产物目录，留空使用项目内默认目录。
- `credential_handles.private_key_path`：CI 上传私钥句柄。

## 上传通道

- `ci`：使用 `miniprogram-ci` 和上传私钥，全程无人值守。
- `wechatide`：使用微信开发者工具，需要用户在窗口内确认；pending 任务不会重复发起。
- `auto`：有私钥走 CI，无私钥走开发者工具。

## 步骤

1. `WX-BUILD`：执行项目构建脚本。
2. `WX-CANDIDATE`：冻结不可变 Git 候选。
3. `WX-READINESS`：检查项目配置、Node、私钥、CI 与开发者工具通道。
4. `WX-UPLOAD`：审批后提交上传并记录平台回执。

## 会话触发测试 CI

在支持会话规则的 Agent 中，选择登记项目与可信 Git 分支，再填写展馆、测试 AppID、版本和 CI 凭据句柄。审批显示授权分支、起始提交和交付参数。群内所选人员可以用日常语言请求交付或查询状态。每次明确的交付请求冻结分支当时的提交，同一提交和交付参数复用原运行。

此入口在独立目录安装锁定依赖，使用 `development` 构建 `dist/wx`。规则需选择产物中实际使用的运行时代码或配置文件，并指定测试地址与需要排除的生产地址。就绪检查和上传步骤均核验该文件。

如果上传结果未知，在工作台按运行 ID、AppID 与版本核对微信平台。已有候选会继续关联原运行。

## 边界

- 不自动提交微信审核。
- 不伪造平台状态。
- 不把 pending 任务写成上传成功。
- 不读取或输出私钥内容。



