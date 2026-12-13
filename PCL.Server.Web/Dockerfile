# Build stage
FROM mcr.microsoft.com/dotnet/sdk:8.0 AS build
WORKDIR /src

# Copy project files
COPY ["PCL.Server.Core/PCL.Server.Core.csproj", "PCL.Server.Core/"]
COPY ["PCL.Server.Web/PCL.Server.Web.csproj", "PCL.Server.Web/"]
COPY ["Directory.Build.props", "."]
COPY ["PCL.Server.sln", "."]

# Restore dependencies
RUN dotnet restore "PCL.Server.Web/PCL.Server.Web.csproj"

# Copy source code
COPY PCL.Server.Core/ PCL.Server.Core/
COPY PCL.Server.Web/ PCL.Server.Web/

# Build and publish
RUN dotnet publish "PCL.Server.Web/PCL.Server.Web.csproj" -c Release -o /app/publish --no-restore

# Runtime stage
FROM mcr.microsoft.com/dotnet/aspnet:8.0-noble AS runtime
WORKDIR /app

# Install required packages for Minecraft server (Java, etc.)
RUN apt-get update && apt-get install -y \
    openjdk-21-jre-headless \
    wget \
    unzip \
    && rm -rf /var/lib/apt/lists/*

# Create non-root user
RUN mkdir -p /app/data/servers /app/data/backups /app/data/runtime /app/logs && chown -R app:app /app/data /app/logs
USER app

# Copy published app
COPY --from=build /app/publish .

# Expose ports
EXPOSE 8080
EXPOSE 25565

# Environment variables
ENV ASPNETCORE_URLS=http://+:8080
ENV PCL_BASE_PATH=/app/data

# Health check
HEALTHCHECK --interval=30s --timeout=10s --start-period=10s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

# Entry point
ENTRYPOINT ["dotnet", "PCL.Server.Web.dll"]