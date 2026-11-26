FROM node:24-alpine AS build
WORKDIR /app
ARG APP
ENV NEXT_TELEMETRY_DISABLED=1 GATEWAY_URL=http://gateway:8080
COPY package.json package-lock.json ./
COPY apps/admin/package.json apps/admin/package.json
COPY apps/storefront/package.json apps/storefront/package.json
RUN npm ci
COPY apps/ apps/
COPY packages/ui/ packages/ui/
RUN npm run build --workspace=@commercehub/${APP}

FROM node:24-alpine
WORKDIR /app
ARG APP
ENV APP=${APP} NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 GATEWAY_URL=http://gateway:8080
COPY --from=build --chown=node:node /app /app
USER node
CMD ["sh","-c","exec npm run start --workspace=@commercehub/$APP -- --hostname 0.0.0.0"]
