FROM node:24.22.1-bookworm-slim@sha256:be8204d4bd327363357f532187b752ff62759c31bedf98e9e18fc08c9cbd605c

WORKDIR /opt/resendbox

COPY package.json package-lock.json ./

RUN npm ci --ignore-scripts --omit=dev && npm cache clean --force

ENV NODE_ENV=production

USER node

EXPOSE 1025 4657

CMD ["sh", "-c", "exec node node_modules/resend-box/dist/cli.js start >/dev/null 2>&1"]
