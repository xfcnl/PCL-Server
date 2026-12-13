using Microsoft.AspNetCore.Builder;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;
using PCL.Server.Core;
using PCL.Server.Web.Hubs;
using PCL.Server.Web.Services;

var builder = WebApplication.CreateBuilder(args);

// 添加服务
builder.Services.AddPCLServerCore(indexPath: Path.Combine(builder.Configuration["PCL_BASE_PATH"] ?? "/app/data", "servers_config.json"));
builder.Services.AddControllers();
builder.Services.AddEndpointsApiExplorer();
builder.Services.AddSwaggerGen();
builder.Services.AddSignalR();
builder.Services.AddCors(options =>
{
    options.AddDefaultPolicy(policy =>
    {
        policy.AllowAnyOrigin()
              .AllowAnyMethod()
              .AllowAnyHeader();
    });
});

// 注册业务服务
builder.Services.AddSingleton<ServerManagerService>();
builder.Services.AddSingleton<ConsoleService>();
builder.Services.AddSingleton<BackupService>();
builder.Services.AddSingleton<PluginModService>();
builder.Services.AddSingleton<FileManagerService>();

var app = builder.Build();

// 配置管道
if (app.Environment.IsDevelopment())
{
    app.UseSwagger();
    app.UseSwaggerUI();
}

app.UseCors();
app.UseDefaultFiles();
app.UseStaticFiles();

app.MapControllers();
app.MapHub<ServerConsoleHub>("/hubs/console");
app.MapGet("/health", () => Results.Ok(new { status = "healthy", timestamp = DateTime.UtcNow }));
app.MapFallbackToFile("index.html");

app.Run();