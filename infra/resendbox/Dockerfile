FROM node:24.22.1-bookworm-slim@sha256:1681862882da07ee5476fee047bcf34138833f1df42633bb25bcb0f438d5bf3d

WORKDIR /opt/resendbox

COPY package.json package-lock.json ./

RUN npm ci --ignore-scripts --omit=dev && npm cache clean --force

ENV NODE_ENV=production

USER node

EXPOSE 1025 4657

CMD ["sh", "-c", "exec node node_modules/resend-box/dist/cli.js start >/dev/null 2>&1"]
