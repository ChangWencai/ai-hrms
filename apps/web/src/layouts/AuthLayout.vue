<script setup lang="ts">
</script>

<template>
  <div class="auth-shell">
    <div class="auth-brand">
      <div class="brand-mark">AI</div>
      <div>
        <strong>AI Native HR</strong>
        <p class="muted small">企业人事与员工自助</p>
      </div>
    </div>
    <main class="auth-main">
      <router-view />
    </main>
    <footer class="auth-footer muted small">
      浏览器只连接 REST Gateway；无权限时入口与内容保持关闭。
    </footer>
  </div>
</template>

<style scoped>
.auth-shell {
  min-height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 20px;
  padding: 24px 16px;
  background: linear-gradient(160deg, #eef2ff 0%, #f8fafc 55%, #f1f5f9 100%);
}

.auth-brand {
  display: flex;
  align-items: center;
  gap: 12px;
}

.brand-mark {
  width: 44px;
  height: 44px;
  border-radius: 12px;
  background: var(--aihr-primary);
  color: #fff;
  font-weight: 700;
  display: flex;
  align-items: center;
  justify-content: center;
}

.auth-main {
  width: 100%;
  max-width: 480px;
  min-width: 0;
}

.auth-footer {
  text-align: center;
  max-width: 460px;
}
</style>
