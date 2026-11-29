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
  --el-color-primary: #c2410c;
  --el-color-primary-light-3: #d4673a;
  --el-color-primary-light-5: #e39a76;
  --el-color-primary-light-7: #f0c3ae;
  --el-color-primary-light-8: #f6d8c9;
  --el-color-primary-light-9: #fdf0e9;
  --el-color-primary-dark-2: #9a3409;
  --el-border-radius-base: 6px;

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
  max-width: 360px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.auth-brand {
  display: flex;
  align-items: center;
  gap: 10px;
}

.auth-brand__mark {
  display: grid;
  place-items: center;
  width: 30px;
  height: 30px;
  border-radius: 4px;
  background: var(--ui-ink);
  color: #fff;
  font-family: var(--font-num);
  font-size: 12px;
  letter-spacing: 0.04em;
}

.auth-brand__name {
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 0.01em;
}

.auth-brand__claim {
  margin: 0 0 24px;
  color: var(--ui-ink-soft);
  font-size: 13px;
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
