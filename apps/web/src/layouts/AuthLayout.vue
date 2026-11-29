<script setup lang="ts">
/**
 * 认证页外壳:左侧品牌面(深墨绿) + 右侧表单面(暖白纸).
 *
 * 布局在这里统一约束,表单列固定 380px 左对齐,避免各页面各自设定宽度
 * 造成"输入框横跨整屏"的问题。窄屏时品牌面折叠成顶部条。
 */
</script>

<template>
  <div class="auth-shell">
    <aside class="auth-brand">
      <div class="auth-brand__inner">
        <router-link to="/login" class="wordmark" aria-label="AI Native HR 首页">
          <span class="wordmark__mark" aria-hidden="true">AI</span>
          <span class="wordmark__text">AI Native HR</span>
        </router-link>

        <p class="auth-brand__claim">
          把入职、假勤、审批和薪酬放在同一条流程链上，
          让人事动作有记录、有依据。
        </p>

        <ul class="auth-brand__facts">
          <li>审批、假勤与薪酬共用同一套流程与权限</li>
          <li>AI 助手只能调用已授权的业务工具</li>
          <li>每一次写入都留下可追溯的审计记录</li>
        </ul>

        <p class="auth-brand__foot">面向中国大陆企业 · 数据留在企业自己的空间内</p>
      </div>
    </aside>

    <main class="auth-main">
      <div class="auth-panel">
        <router-view />
      </div>
    </main>
  </div>
</template>

<style scoped>
.auth-shell {
  /* 认证页局部覆盖 Element Plus 主色:深绿替代默认蓝,不影响其他模块。 */
  --el-color-primary: var(--accent);
  --el-color-primary-light-3: #2f7f5f;
  --el-color-primary-light-5: #5aa285;
  --el-color-primary-light-7: #9cc7b3;
  --el-color-primary-light-8: #c3dccf;
  --el-color-primary-light-9: var(--accent-soft);
  --el-color-primary-dark-2: var(--accent-ink);
  --el-border-radius-base: 6px;

  display: grid;
  grid-template-columns: minmax(360px, 46fr) minmax(420px, 54fr);
  min-height: 100%;
  background: var(--paper);
  color: var(--ink);
  font-family: var(--font-ui);
}

.auth-brand {
  background: var(--ink);
  color: #f2f4f1;
  display: flex;
  align-items: center;
  padding: 56px clamp(32px, 5vw, 72px);
}

.auth-brand__inner {
  display: flex;
  flex-direction: column;
  gap: 28px;
  max-width: 420px;
}

.wordmark {
  display: inline-flex;
  align-items: center;
  gap: 12px;
  color: inherit;
  text-decoration: none;
}

.wordmark__mark {
  width: 38px;
  height: 38px;
  display: grid;
  place-items: center;
  border: 1px solid rgba(242, 244, 241, 0.42);
  border-radius: 4px;
  font-family: var(--font-num);
  font-size: 14px;
  letter-spacing: 0.04em;
}

.wordmark__text {
  font-family: var(--font-serif);
  font-size: 19px;
  letter-spacing: 0.02em;
}

.auth-brand__claim {
  margin: 0;
  font-family: var(--font-serif);
  font-size: clamp(22px, 2.1vw, 27px);
  line-height: 1.62;
  letter-spacing: 0.01em;
}

.auth-brand__facts {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 12px;
  font-size: 14px;
  line-height: 1.6;
  color: rgba(242, 244, 241, 0.78);
}

.auth-brand__facts li {
  padding-left: 16px;
  border-left: 1px solid rgba(242, 244, 241, 0.28);
}

.auth-brand__foot {
  margin: 0;
  font-size: 12px;
  letter-spacing: 0.02em;
  color: rgba(242, 244, 241, 0.55);
}

.auth-main {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  padding: 56px clamp(24px, 6vw, 96px);
}

.auth-panel {
  width: 100%;
  max-width: 380px;
}

@media (max-width: 900px) {
  .auth-shell {
    grid-template-columns: 1fr;
    grid-template-rows: auto 1fr;
  }

  .auth-brand {
    padding: 22px 20px;
    align-items: flex-start;
  }

  .auth-brand__inner {
    gap: 10px;
    max-width: none;
  }

  .auth-brand__claim {
    font-size: 16px;
    line-height: 1.55;
  }

  /* 窄屏只保留一句定位,事实清单与页脚让位给表单。 */
  .auth-brand__facts,
  .auth-brand__foot {
    display: none;
  }

  .auth-main {
    align-items: flex-start;
    padding: 28px 20px calc(32px + env(safe-area-inset-bottom, 0px));
  }

  .auth-panel {
    max-width: 100%;
  }
}
</style>
