<script setup lang="ts">
/**
 * 认证页外壳:整页一张浅底,360px 表单列居中偏上。
 * 没有左右分栏、没有深色块 —— 品牌只以字标与一句话出现。
 */
</script>

<template>
  <div class="auth-shell">
    <main class="auth-main">
      <div class="auth-panel">
        <header class="auth-brand">
          <span class="auth-brand__mark" aria-hidden="true">AI</span>
          <span class="auth-brand__name">AI Native HR</span>
        </header>
        <p class="auth-brand__claim">人事与员工自助，一处办理。</p>

        <router-view />
      </div>
    </main>
    <footer class="auth-footer">v1.0 · 企业人事与员工自助</footer>
  </div>
</template>

<style scoped>
.auth-shell {
  /* 登录页主按钮用石墨色:白卡上的饱和橙面积太大会读成"警告",
     橙色只保留给链接与角标。 */
  --el-color-primary: var(--ui-ink);
  --el-color-primary-light-3: #3a3d42;
  --el-color-primary-light-5: #5c6066;
  --el-color-primary-light-7: #9aa0a6;
  --el-color-primary-light-8: #c7cacd;
  --el-color-primary-light-9: #f2f2f0;
  --el-color-primary-dark-2: #000000;

  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 40px;
  min-height: 100%;
  padding: 48px 20px calc(32px + env(safe-area-inset-bottom, 0px));
  background: var(--ui-bg);
  color: var(--ui-ink);
  font-family: var(--font-ui);
}

.auth-main {
  width: 100%;
  display: flex;
  justify-content: center;
}

.auth-panel {
  width: 100%;
  max-width: 380px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 28px;
  background: var(--ui-surface);
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-radius);
  box-shadow: var(--ui-shadow-sm);
}

.auth-brand {
  display: flex;
  align-items: center;
  gap: 10px;
}

.auth-brand__mark {
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  border-radius: 3px;
  background: var(--ui-ink);
  color: #fff;
  font-family: var(--font-num);
  font-size: 11px;
  letter-spacing: 0.04em;
}

.auth-brand__name {
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 0.01em;
}

.auth-brand__claim {
  margin: 2px 0 20px;
  color: var(--ui-ink-soft);
  font-size: 12.5px;
  line-height: 1.6;
}

.auth-footer {
  color: var(--ui-ink-faint);
  font-size: 12px;
  letter-spacing: 0.02em;
}

@media (max-width: 600px) {
  .auth-shell {
    justify-content: flex-start;
    padding-top: 40px;
    gap: 28px;
  }

  .auth-panel {
    max-width: 100%;
  }
}
</style>
