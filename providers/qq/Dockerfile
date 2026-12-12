FROM node:24-alpine
WORKDIR /srv
COPY --chown=node:node package.json package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund && npm cache clean --force \
    && mkdir -m 700 /state && chown node:node /state
COPY --chown=node:node server.cjs ./
USER node
ENV ZAITING_QQ_BIND=0.0.0.0
CMD ["node", "server.cjs"]
