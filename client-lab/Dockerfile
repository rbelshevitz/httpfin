FROM mcr.microsoft.com/playwright:v1.64.1-noble

WORKDIR /work
RUN apt-get update \
    && apt-get install -y --no-install-recommends curl python3 \
    && rm -rf /var/lib/apt/lists/*
COPY package.json smoke.mjs ./
COPY postman ./postman
RUN npm install --omit=dev
RUN npx playwright install chrome msedge webkit

ENTRYPOINT ["node", "/work/smoke.mjs"]
