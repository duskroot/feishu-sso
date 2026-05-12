<script setup lang="ts">
const login = () => {
  const redirectUri = new URLSearchParams(window.location.search).get('redirect_uri') ?? window.location.origin;
  window.location.href = `/sso/login?redirect_uri=${encodeURIComponent(redirectUri)}`;
};
</script>

<template>
  <main class="login-page">
    <button class="feishu-login" type="button" @click="login">
      飞书授权登录
    </button>
  </main>
</template>
