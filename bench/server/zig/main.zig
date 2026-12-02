//! The users API (../README.md) on Zig's standard library: std.Io's
//! threaded implementation (a thread per connection), std.http.Server,
//! std.json, and the HTML escaped by hand (std has no templates). What
//! ../go, ../roc and ../asuka serve too. `PORT=8080 ./server`.
const std = @import("std");
const Io = std.Io;
const http = std.http;

// No alternate signal stack: std's default gives every thread 256 KiB of
// thread-local memory, resident from the thread's start, for a crash's
// stack trace. With a thread per connection, this server peaked at
// 44 MB with it and 10 MB without, at the same speed.
pub const std_options: std.Options = .{ .signal_stack_size = null };

const User = struct {
    id: i64,
    name: []const u8,
    email: []const u8,
    age: i64,
    active: bool,
    bio: []const u8,
};

const NewUser = struct {
    name: []const u8,
    email: []const u8,
    age: i64,
};

const Page = struct {
    total: usize,
    users: []const User,
};

const json_type: http.Header = .{ .name = "content-type", .value = "application/json" };
const html_type: http.Header = .{ .name = "content-type", .value = "text/html; charset=utf-8" };
const text_type: http.Header = .{ .name = "content-type", .value = "text/plain; charset=utf-8" };

var users: []User = &.{};

fn makeUsers(arena: std.mem.Allocator, n: i64) ![]User {
    const us = try arena.alloc(User, @intCast(n));
    for (us, 1..) |*u, i| {
        const id: i64 = @intCast(i);
        u.* = .{
            .id = id,
            .name = try std.fmt.allocPrint(arena, "User {d}", .{id}),
            .email = try std.fmt.allocPrint(arena, "user{d}@example.com", .{id}),
            .age = 18 + @mod(id * 7, 60),
            .active = @mod(id, 3) != 0,
            .bio = try std.fmt.allocPrint(arena, "Likes <b>tea</b> & \"code\" #{d}", .{id}),
        };
    }
    return us;
}

fn findUser(id: []const u8) ?User {
    const n = std.fmt.parseInt(i64, id, 10) catch return null;
    if (n < 1 or n > users.len) return null;
    return users[@intCast(n - 1)];
}

fn queryInt(query: []const u8, name: []const u8, default: i64) i64 {
    var it = std.mem.splitScalar(u8, query, '&');
    while (it.next()) |pair| {
        const eq = std.mem.indexOfScalar(u8, pair, '=') orelse continue;
        if (!std.mem.eql(u8, pair[0..eq], name)) continue;
        return std.fmt.parseInt(i64, pair[eq + 1 ..], 10) catch default;
    }
    return default;
}

fn writeEscaped(w: *Io.Writer, s: []const u8) !void {
    var start: usize = 0;
    for (s, 0..) |c, i| {
        const rep: []const u8 = switch (c) {
            '&' => "&amp;",
            '<' => "&lt;",
            '>' => "&gt;",
            '"' => "&#34;",
            '\'' => "&#39;",
            else => continue,
        };
        try w.writeAll(s[start..i]);
        try w.writeAll(rep);
        start = i + 1;
    }
    try w.writeAll(s[start..]);
}

fn sendJson(req: *http.Server.Request, a: std.mem.Allocator, status: http.Status, value: anytype) !void {
    const body = try std.fmt.allocPrint(a, "{f}", .{std.json.fmt(value, .{})});
    try req.respond(body, .{ .status = status, .extra_headers = &.{json_type} });
}

fn notFound(req: *http.Server.Request) !void {
    try req.respond("{\"error\":\"not found\"}", .{ .status = .not_found, .extra_headers = &.{json_type} });
}

fn invalid(req: *http.Server.Request) !void {
    try req.respond("{\"error\":\"invalid user\"}", .{ .status = .bad_request, .extra_headers = &.{json_type} });
}

fn listUsers(req: *http.Server.Request, a: std.mem.Allocator, query: []const u8) !void {
    const min_age = queryInt(query, "min_age", 0);
    const offset: usize = @intCast(std.math.clamp(queryInt(query, "offset", 0), 0, 1_000_000));
    const limit: usize = @intCast(std.math.clamp(queryInt(query, "limit", 20), 0, 100));
    var matching: std.ArrayList(User) = .empty;
    for (users) |u| {
        if (u.age >= min_age) try matching.append(a, u);
    }
    const start = @min(offset, matching.items.len);
    const end = @min(start + limit, matching.items.len);
    try sendJson(req, a, .ok, Page{ .total = matching.items.len, .users = matching.items[start..end] });
}

fn createUser(req: *http.Server.Request, a: std.mem.Allocator) !void {
    const len = req.head.content_length orelse return invalid(req);
    if (len > 64 * 1024) return invalid(req);
    var buf: [4096]u8 = undefined;
    const r = req.readerExpectNone(&buf);
    const body = try r.readAllocAll(a, @intCast(len));
    const u = std.json.parseFromSliceLeaky(NewUser, a, body, .{ .ignore_unknown_fields = true }) catch return invalid(req);
    if (u.name.len == 0 or std.mem.indexOfScalar(u8, u.email, '@') == null or u.age < 0 or u.age > 150) return invalid(req);
    try sendJson(req, a, .created, User{ .id = 1001, .name = u.name, .email = u.email, .age = u.age, .active = true, .bio = "" });
}

fn userPage(req: *http.Server.Request, a: std.mem.Allocator, u: User) !void {
    var out: Io.Writer.Allocating = .init(a);
    const w = &out.writer;
    try w.writeAll("<!DOCTYPE html><html><head><title>");
    try writeEscaped(w, u.name);
    try w.writeAll("</title></head><body><h1>");
    try writeEscaped(w, u.name);
    try w.writeAll("</h1><p>");
    try writeEscaped(w, u.bio);
    try w.writeAll("</p><p>");
    try writeEscaped(w, u.email);
    try w.writeAll("</p><ul>");
    var k: i64 = 0;
    while (k < 10) : (k += 1) {
        const o = users[@intCast(@mod(u.id + k, 1000))];
        try w.print("<li><a href=\"/users/{d}\">", .{o.id});
        try writeEscaped(w, o.name);
        try w.print("</a> ({d})</li>", .{o.age});
    }
    try w.writeAll("</ul></body></html>");
    try req.respond(out.written(), .{ .extra_headers = &.{html_type} });
}

fn handle(req: *http.Server.Request, a: std.mem.Allocator) !void {
    const target = req.head.target;
    const q = std.mem.indexOfScalar(u8, target, '?');
    const path = target[0 .. q orelse target.len];
    const query = if (q) |i| target[i + 1 ..] else "";
    const method = req.head.method;

    if (std.mem.eql(u8, path, "/health") and method == .GET) {
        return req.respond("ok", .{ .extra_headers = &.{text_type} });
    }
    if (std.mem.eql(u8, path, "/api/users")) {
        if (method == .GET) return listUsers(req, a, query);
        if (method == .POST) return createUser(req, a);
        return notFound(req);
    }
    if (method == .GET) {
        if (std.mem.startsWith(u8, path, "/api/users/")) {
            const u = findUser(path["/api/users/".len..]) orelse return notFound(req);
            return sendJson(req, a, .ok, u);
        }
        if (std.mem.startsWith(u8, path, "/users/")) {
            const u = findUser(path["/users/".len..]) orelse return notFound(req);
            return userPage(req, a, u);
        }
    }
    return notFound(req);
}

// serve answers one connection's requests, one after another, until it
// closes; each request's allocations go in an arena reset after it.
fn serve(io: Io, gpa: std.mem.Allocator, stream: Io.net.Stream) void {
    defer stream.close(io);
    var in_buf: [16 * 1024]u8 = undefined;
    var out_buf: [16 * 1024]u8 = undefined;
    var reader = stream.reader(io, &in_buf);
    var writer = stream.writer(io, &out_buf);
    var server = http.Server.init(&reader.interface, &writer.interface);
    var arena = std.heap.ArenaAllocator.init(gpa);
    defer arena.deinit();
    while (true) {
        var req = server.receiveHead() catch return;
        handle(&req, arena.allocator()) catch return;
        if (!req.head.keep_alive) return;
        _ = arena.reset(.retain_capacity);
    }
}

pub fn main(init: std.process.Init) !void {
    const io = init.io;
    users = try makeUsers(init.arena.allocator(), 1000);
    const port = std.fmt.parseInt(u16, init.environ_map.get("PORT") orelse "8080", 10) catch 8080;
    const addr = try Io.net.IpAddress.parse("127.0.0.1", port);
    var listener = try addr.listen(io, .{ .reuse_address = true });
    defer listener.deinit(io);
    std.debug.print("listening on 127.0.0.1:{d}\n", .{port});

    var group: Io.Group = .init;
    defer group.cancel(io);
    while (true) {
        const stream = listener.accept(io) catch |err| {
            std.debug.print("accept: {t}\n", .{err});
            continue;
        };
        group.concurrent(io, serve, .{ io, init.gpa, stream }) catch {
            stream.close(io);
        };
    }
}
