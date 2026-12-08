FROM node:22-bookworm-slim
WORKDIR /opt/cryol
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json apps/web/package.json
COPY apps/worker/package.json apps/worker/package.json
RUN corepack pnpm install --frozen-lockfile --filter @cryol/worker --prod
COPY apps/worker/src apps/worker/src
USER node
HEALTHCHECK --interval=5s --timeout=3s --start-period=15s --retries=12 CMD ["node","-e","fetch('http://127.0.0.1:9090/health').then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"]
CMD ["node","apps/worker/src/main.mjs"]
