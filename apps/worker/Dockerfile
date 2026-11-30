FROM node:22-bookworm-slim
WORKDIR /opt/cryol
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json apps/web/package.json
COPY apps/worker/package.json apps/worker/package.json
RUN corepack pnpm install --frozen-lockfile --filter @cryol/worker --prod
COPY apps/worker/src apps/worker/src
USER node
CMD ["node","apps/worker/src/main.mjs"]
