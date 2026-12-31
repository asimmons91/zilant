# Patch 6/7 endless method definitions (original MIT fixture).
def answer = 42
def double(n) = n * 2
def greet(name) = puts "hi #{name}"
def self.zero = 0
def collect(value) = value rescue nil
class Counter
  def next_value = @value
  def self.build = new
end
