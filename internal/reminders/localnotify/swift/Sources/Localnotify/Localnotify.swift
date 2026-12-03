import Foundation
import UserNotifications

func makeScheduler() throws -> any Scheduler { NativeScheduler.shared }

/// NativeScheduler schedules local notifications with UserNotifications.
final class NativeScheduler: NSObject, Scheduler, UNUserNotificationCenterDelegate {
    static let shared = NativeScheduler()

    private var pendingTodo = ""
    private var openHandler: (@Sendable (String) -> Void)?

    private override init() {
        super.init()
        UNUserNotificationCenter.current().delegate = self
    }

    func authorize() async throws -> Bool {
        let center = UNUserNotificationCenter.current()
        return try await center.requestAuthorization(options: [.alert, .sound, .badge])
    }

    func schedule(id: String, atUnixMicro: Int64, title: String, body: String, todoID: String) async throws {
        let center = UNUserNotificationCenter.current()
        let settings = await center.notificationSettings()
        switch settings.authorizationStatus {
        case .authorized, .provisional, .ephemeral:
            break
        case .notDetermined:
            if try await center.requestAuthorization(options: [.alert, .sound, .badge]) == false {
                throw LocalnotifyError.unauthorized
            }
        case .denied:
            throw LocalnotifyError.unauthorized
        @unknown default:
            throw LocalnotifyError.unauthorized
        }

        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        content.sound = .default
        content.userInfo = ["todoID": todoID]

        let date = Date(timeIntervalSince1970: Double(atUnixMicro) / 1_000_000)
        let parts = Calendar.current.dateComponents(
            [.year, .month, .day, .hour, .minute, .second],
            from: date
        )
        let trigger = UNCalendarNotificationTrigger(dateMatching: parts, repeats: false)
        let request = UNNotificationRequest(identifier: id, content: content, trigger: trigger)
        try await center.add(request)
    }

    func cancel(id: String) async throws {
        let center = UNUserNotificationCenter.current()
        center.removePendingNotificationRequests(withIdentifiers: [id])
        center.removeDeliveredNotifications(withIdentifiers: [id])
    }

    func cancelAll() async throws {
        let center = UNUserNotificationCenter.current()
        center.removeAllPendingNotificationRequests()
        center.removeAllDeliveredNotifications()
    }

    func pending() async throws -> String {
        let todo = pendingTodo
        pendingTodo = ""
        return todo
    }

    func onOpen(f: @escaping @Sendable (String) -> Void) -> any Closer {
        openHandler = f
        return NativeCloser { [weak self] in
            self?.openHandler = nil
        }
    }

    func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse
    ) async {
		guard let todo = response.notification.request.content.userInfo["todoID"] as? String,
		      !todo.isEmpty else { return }
		if let handler = openHandler {
			handler(todo)
			pendingTodo = ""
		} else {
			pendingTodo = todo
		}
    }

    func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        return [.banner, .sound]
    }
}
