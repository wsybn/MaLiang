FROM node:22-bookworm-slim
WORKDIR /app
ENV PUPPETEER_SKIP_DOWNLOAD=true
COPY package.json pnpm-lock.yaml ./
RUN corepack enable && corepack pnpm install --frozen-lockfile
COPY index.html components.json tsconfig*.json *.config.* ./
COPY public/ public/
COPY src/ src/
EXPOSE 5173
CMD ["pnpm", "dev", "--host", "0.0.0.0"]
